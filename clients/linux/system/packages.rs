//! Phase 13 Linux reviewed tool finding, isolated credential-free smoke testing,
//! and bounded host installation via the Phase 6 polkit helper (R15, P13-04).

use std::fmt;
use std::fs;
use std::time::{SystemTime, UNIX_EPOCH};

use crate::clock::Clock;
use crate::sha256::Sha256;
use crate::system::helper::{
    validate_and_authorize_helper_call, ApprovedSystemGrant, HelperError, PrivilegedOperation,
};

/// Provenance of a proposed missing package or conversion tool.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RepositoryTrust {
    OfficialSignedRepo {
        repo_url: String,
        signing_key_id: String,
    },
    UntrustedWebpageCommand {
        page_url: String,
        shell_snippet: String,
    },
}

/// Complete review metadata recorded before any smoke test or installation (Step 4).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PackageMetadata {
    pub package_name: String,
    pub version: String,
    pub publisher: String,
    pub license: String,
    pub arch: String,
    pub sha256_hex: String,
    pub network_required: bool,
    pub package_changes: Vec<String>,
    pub verify_command: String,
    pub uninstall_instructions: String,
    pub trust: RepositoryTrust,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SmokeTestOutcome {
    pub passed: bool,
    pub host_credentials_stripped: bool,
    pub disposable_dir_cleaned: bool,
    pub output_sha256: String,
    pub summary: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ReviewedPackagePlan {
    pub metadata: PackageMetadata,
    pub review_digest: String,
    pub smoke_outcome: SmokeTestOutcome,
    pub exact_changes_summary: String,
    pub rollback_summary: String,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct HostPackageState {
    pub installed_packages: Vec<(String, String)>,
    pub change_count: usize,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HostInstallReceipt {
    pub package_name: String,
    pub version: String,
    pub helper_authorization: String,
    pub verify_command: String,
    pub rollback_instructions: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PackageError {
    WebpageCommandNotConsent(String),
    InsecureRepository(String),
    InvalidMetadata(String),
    ArchitectureMismatch { expected: String, actual: String },
    SmokeTestFailed(String),
    UnapprovedHostInstall(String),
    VersionInvalidatedReview { approved: String, current: String },
    HelperRejected(HelperError),
}

impl fmt::Display for PackageError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::WebpageCommandNotConsent(msg) => write!(f, "webpage command not consent: {msg}"),
            Self::InsecureRepository(msg) => write!(f, "insecure repository: {msg}"),
            Self::InvalidMetadata(msg) => write!(f, "invalid package metadata: {msg}"),
            Self::ArchitectureMismatch { expected, actual } => {
                write!(
                    f,
                    "architecture mismatch: host={expected}, package={actual}"
                )
            }
            Self::SmokeTestFailed(msg) => write!(f, "isolated smoke test failed: {msg}"),
            Self::UnapprovedHostInstall(msg) => {
                write!(
                    f,
                    "host install blocked without exact owner authorization: {msg}"
                )
            }
            Self::VersionInvalidatedReview { approved, current } => write!(
                f,
                "package version {current} invalidates prior review for {approved}"
            ),
            Self::HelperRejected(err) => write!(f, "helper rejected grant: {err}"),
        }
    }
}

fn is_hex_sha256(s: &str) -> bool {
    s.len() == 64 && s.bytes().all(|b| b.is_ascii_hexdigit())
}

pub fn compute_package_review_digest(meta: &PackageMetadata) -> String {
    let mut h = Sha256::default();
    for part in [
        meta.package_name.as_str(),
        meta.version.as_str(),
        meta.publisher.as_str(),
        meta.license.as_str(),
        meta.arch.as_str(),
        meta.sha256_hex.as_str(),
        meta.verify_command.as_str(),
        meta.uninstall_instructions.as_str(),
    ] {
        h.update(part.as_bytes());
        h.update(b"|");
    }
    h.finalize_hex()
}

/// Validates repository provenance & package metadata, runs an isolated disposable smoke test
/// with zero host credentials, cleans temporary state, and prepares an explicit change plan.
pub fn review_and_smoketest_package<F>(
    meta: &PackageMetadata,
    host_arch: &str,
    sample_fixture: &[u8],
    smoke_runner: F,
) -> Result<ReviewedPackagePlan, PackageError>
where
    F: FnOnce(&std::path::Path, &[(&str, &str)], &[u8]) -> Result<Vec<u8>, String>,
{
    match &meta.trust {
        RepositoryTrust::UntrustedWebpageCommand { page_url, .. } => {
            return Err(PackageError::WebpageCommandNotConsent(format!(
                "refusing webpage install snippet from {page_url}; inspect official docs & signed repo metadata first"
            )));
        }
        RepositoryTrust::OfficialSignedRepo {
            repo_url,
            signing_key_id,
        } => {
            if !repo_url.starts_with("https://") || signing_key_id.trim().is_empty() {
                return Err(PackageError::InsecureRepository(
                    "repository must use HTTPS and non-empty signing key ID".to_string(),
                ));
            }
        }
    }

    if meta.package_name.trim().is_empty()
        || meta.version.trim().is_empty()
        || meta.publisher.trim().is_empty()
        || meta.license.trim().is_empty()
        || meta.verify_command.trim().is_empty()
        || meta.uninstall_instructions.trim().is_empty()
        || !is_hex_sha256(&meta.sha256_hex)
    {
        return Err(PackageError::InvalidMetadata(
            "publisher, license, verify_cmd, uninstall_instructions, and 64-hex sha256 are required".to_string(),
        ));
    }

    if meta.arch != host_arch && meta.arch != "all" && meta.arch != "noarch" {
        return Err(PackageError::ArchitectureMismatch {
            expected: host_arch.to_string(),
            actual: meta.arch.clone(),
        });
    }

    // Create disposable temp workspace cleanly; zero host credentials passed into environment.
    let uniq = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(1);
    let scratch_dir = std::env::temp_dir().join(format!(
        "friday-pkg-smoke-{}-{uniq}",
        meta.package_name
            .replace(|c: char| !c.is_ascii_alphanumeric(), "_")
    ));
    fs::create_dir_all(&scratch_dir).map_err(|e| PackageError::SmokeTestFailed(e.to_string()))?;

    let stripped_env = [
        ("PATH", "/usr/bin:/bin"),
        ("HOME", scratch_dir.to_str().unwrap_or("/tmp")),
        ("FRIDAY_CREDENTIAL_ISOLATED", "1"),
    ];
    let run_res = smoke_runner(&scratch_dir, &stripped_env, sample_fixture);
    let _ = fs::remove_dir_all(&scratch_dir);
    let cleaned = !scratch_dir.exists();

    let output_bytes = run_res.map_err(PackageError::SmokeTestFailed)?;
    let mut out_hash = Sha256::default();
    out_hash.update(&output_bytes);
    let output_sha256 = out_hash.finalize_hex();

    let changes_text = if meta.package_changes.is_empty() {
        format!("install {}@{}", meta.package_name, meta.version)
    } else {
        meta.package_changes.join(", ")
    };

    Ok(ReviewedPackagePlan {
        review_digest: compute_package_review_digest(meta),
        smoke_outcome: SmokeTestOutcome {
            passed: true,
            host_credentials_stripped: true,
            disposable_dir_cleaned: cleaned,
            output_sha256,
            summary: format!(
                "Disposable smoke test passed cleanly for {}@{} ({} license, arch={})",
                meta.package_name, meta.version, meta.license, meta.arch
            ),
        },
        exact_changes_summary: format!(
            "Scope changes: {}; network_required={}",
            changes_text, meta.network_required
        ),
        rollback_summary: meta.uninstall_instructions.clone(),
        metadata: meta.clone(),
    })
}

/// Authorizes and records an approved host package installation via Phase 6's bounded polkit helper.
/// `P13-04`: Unapproved packages (`grant == None`) fail closed with ZERO modifications to `host_state`.
pub fn authorize_host_package_install(
    plan: &ReviewedPackagePlan,
    grant: Option<&ApprovedSystemGrant>,
    actual_caller_uid: u32,
    host_state: &mut HostPackageState,
    clock: &dyn Clock,
) -> Result<HostInstallReceipt, PackageError> {
    if !plan.smoke_outcome.passed {
        return Err(PackageError::SmokeTestFailed(
            "smoke test must pass before host installation".to_string(),
        ));
    }

    let grant = grant.ok_or_else(|| {
        PackageError::UnapprovedHostInstall(format!(
            "{}@{} has no owner authorization",
            plan.metadata.package_name, plan.metadata.version
        ))
    })?;

    match &grant.operation {
        PrivilegedOperation::InstallReviewedPackage {
            package_name,
            version,
        } => {
            if package_name != &plan.metadata.package_name || version != &plan.metadata.version {
                return Err(PackageError::VersionInvalidatedReview {
                    approved: format!("{package_name}@{version}"),
                    current: format!("{}@{}", plan.metadata.package_name, plan.metadata.version),
                });
            }
        }
        _ => {
            return Err(PackageError::UnapprovedHostInstall(
                "grant operation mismatch (expected InstallReviewedPackage)".to_string(),
            ));
        }
    }

    let auth_verdict = validate_and_authorize_helper_call(grant, actual_caller_uid, clock)
        .map_err(PackageError::HelperRejected)?;

    host_state.installed_packages.push((
        plan.metadata.package_name.clone(),
        plan.metadata.version.clone(),
    ));
    host_state.change_count += 1;

    Ok(HostInstallReceipt {
        package_name: plan.metadata.package_name.clone(),
        version: plan.metadata.version.clone(),
        helper_authorization: auth_verdict,
        verify_command: plan.metadata.verify_command.clone(),
        rollback_instructions: plan.rollback_summary.clone(),
    })
}
