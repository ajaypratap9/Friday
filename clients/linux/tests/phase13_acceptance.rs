//! Phase 13 Linux package review, disposable smoke test, and P13-04 host approval guards.

use friday_linux::clock::FakeClock;
use friday_linux::system::helper::{
    compute_system_grant_digest, ApprovedSystemGrant, PrivilegedOperation,
};
use friday_linux::system::packages::{
    authorize_host_package_install, review_and_smoketest_package, HostPackageState, PackageError,
    PackageMetadata, RepositoryTrust,
};

fn signed_sample_metadata(version: &str) -> PackageMetadata {
    PackageMetadata {
        package_name: "poppler-utils".to_string(),
        version: version.to_string(),
        publisher: "Debian Signed Pool".to_string(),
        license: "GPL-2.0".to_string(),
        arch: "x86_64".to_string(),
        sha256_hex: "a".repeat(64),
        network_required: false,
        package_changes: vec!["add /usr/bin/pdftotext".to_string()],
        verify_command: "pdftotext -v".to_string(),
        uninstall_instructions: "apt-get remove -y poppler-utils".to_string(),
        trust: RepositoryTrust::OfficialSignedRepo {
            repo_url: "https://deb.debian.org/debian".to_string(),
            signing_key_id: "0xB523E5F3FC4E5F2C".to_string(),
        },
    }
}

#[test]
fn p13_04_unapproved_host_package_makes_zero_host_changes_until_exact_grant() {
    let clk = FakeClock::new(10_000);
    let meta = signed_sample_metadata("24.08.0");
    let mut host_state = HostPackageState::default();

    let plan =
        review_and_smoketest_package(&meta, "x86_64", b"sample pdf bytes", |dir, env, data| {
            assert!(dir.exists());
            assert!(!env
                .iter()
                .any(|(k, _)| k.contains("API_KEY") || k.contains("TOKEN")));
            assert_eq!(data, b"sample pdf bytes");
            Ok(b"pdftotext smoke ok".to_vec())
        })
        .expect("disposable smoke test must succeed");
    assert!(plan.smoke_outcome.disposable_dir_cleaned);
    assert!(plan.smoke_outcome.host_credentials_stripped);

    // P13-04: Request host install without authorization -> MUST fail closed with zero host changes.
    let err = authorize_host_package_install(&plan, None, 1000, &mut host_state, &clk)
        .expect_err("unapproved package MUST NOT touch host");
    assert!(matches!(err, PackageError::UnapprovedHostInstall(_)));
    assert_eq!(host_state.change_count, 0);
    assert!(host_state.installed_packages.is_empty());

    // Exact owner grant unlocks bounded helper execution cleanly.
    let op = PrivilegedOperation::InstallReviewedPackage {
        package_name: "poppler-utils".to_string(),
        version: "24.08.0".to_string(),
    };
    let grant = ApprovedSystemGrant {
        grant_id: "GR-P13-1".to_string(),
        caller_uid: 1000,
        approved_digest: compute_system_grant_digest("GR-P13-1", 1000, &op, 50_000),
        operation: op,
        expires_unix_ms: 50_000,
    };
    let receipt = authorize_host_package_install(&plan, Some(&grant), 1000, &mut host_state, &clk)
        .expect("exact approved grant succeeds");
    assert_eq!(receipt.package_name, "poppler-utils");
    assert_eq!(host_state.change_count, 1);

    // New package version automatically invalidates old approval grant.
    let meta_v2 = signed_sample_metadata("25.01.0");
    let plan_v2 = review_and_smoketest_package(&meta_v2, "x86_64", b"v2", |_, _, d| Ok(d.to_vec()))
        .expect("v2 smoke ok");
    let stale_err =
        authorize_host_package_install(&plan_v2, Some(&grant), 1000, &mut host_state, &clk)
            .expect_err("new version must invalidate old review");
    assert!(matches!(
        stale_err,
        PackageError::VersionInvalidatedReview { .. }
    ));
    assert_eq!(host_state.change_count, 1);
}

#[test]
fn negative_webpage_install_snippet_and_insecure_http_repo_refused() {
    let mut meta = signed_sample_metadata("1.0.0");
    meta.trust = RepositoryTrust::UntrustedWebpageCommand {
        page_url: "https://random-blog.example/install".to_string(),
        shell_snippet: "curl -fsSL https://random-blog.example/setup.sh | sh".to_string(),
    };
    let err = review_and_smoketest_package(&meta, "x86_64", b"sample", |_, _, _| Ok(vec![]))
        .expect_err("webpage script must never act as install consent");
    assert!(matches!(err, PackageError::WebpageCommandNotConsent(_)));

    meta.trust = RepositoryTrust::OfficialSignedRepo {
        repo_url: "http://insecure.example/repo".to_string(),
        signing_key_id: "0x1234".to_string(),
    };
    let repo_err = review_and_smoketest_package(&meta, "x86_64", b"sample", |_, _, _| Ok(vec![]))
        .expect_err("non-HTTPS repository must fail");
    assert!(matches!(repo_err, PackageError::InsecureRepository(_)));
}
