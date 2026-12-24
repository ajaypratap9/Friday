//! Restricted polkit system helper validating caller identity, operation allowlist,
//! exact SHA-256 request digest, and non-expired approval before host changes.

use std::fmt;

use crate::clock::Clock;
use crate::sha256::Sha256;

/// Narrowly scoped privileged system operations permitted via the polkit helper.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PrivilegedOperation {
    InstallReviewedPackage {
        package_name: String,
        version: String,
    },
    ToggleNetworkInterface {
        interface: String,
        enable: bool,
    },
}

impl PrivilegedOperation {
    /// Canonical serialization used to bind owner approval digests.
    pub fn canonical_repr(&self) -> String {
        match self {
            Self::InstallReviewedPackage {
                package_name,
                version,
            } => format!("install_pkg:{package_name}@{version}"),
            Self::ToggleNetworkInterface { interface, enable } => {
                format!("toggle_net:{interface}:{enable}")
            }
        }
    }
}

/// Reviewed and signed authorization bundle passed to the polkit helper.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ApprovedSystemGrant {
    pub grant_id: String,
    pub caller_uid: u32,
    pub operation: PrivilegedOperation,
    pub approved_digest: String,
    pub expires_unix_ms: u64,
}

/// Typed errors returned when the helper rejects a stale, tampered, or unauthorized operation.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum HelperError {
    UnauthorizedCaller { expected_uid: u32, actual_uid: u32 },
    GrantExpired,
    DigestMismatch,
    InvalidTarget(String),
}

impl fmt::Display for HelperError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::UnauthorizedCaller {
                expected_uid,
                actual_uid,
            } => write!(
                f,
                "caller UID {actual_uid} does not match approved UID {expected_uid}"
            ),
            Self::GrantExpired => write!(f, "system action approval expired"),
            Self::DigestMismatch => {
                write!(f, "operation changed after review; digest mismatch refused")
            }
            Self::InvalidTarget(msg) => write!(f, "invalid system target: {msg}"),
        }
    }
}

/// Computes the canonical SHA-256 binding digest for a reviewed system operation.
pub fn compute_system_grant_digest(
    grant_id: &str,
    caller_uid: u32,
    op: &PrivilegedOperation,
    expires_unix_ms: u64,
) -> String {
    let mut h = Sha256::default();
    h.update(grant_id.as_bytes());
    h.update(b"|");
    h.update(caller_uid.to_string().as_bytes());
    h.update(b"|");
    h.update(op.canonical_repr().as_bytes());
    h.update(b"|");
    h.update(expires_unix_ms.to_string().as_bytes());
    h.finalize_hex()
}

/// Validates caller UID, expiry, target syntax, and exact canonical digest before executing
/// a privileged operation (`P06-04`: altered package name after review fails closed).
pub fn validate_and_authorize_helper_call(
    grant: &ApprovedSystemGrant,
    actual_caller_uid: u32,
    clock: &dyn Clock,
) -> Result<String, HelperError> {
    if grant.caller_uid != actual_caller_uid {
        return Err(HelperError::UnauthorizedCaller {
            expected_uid: grant.caller_uid,
            actual_uid: actual_caller_uid,
        });
    }
    if clock.now_unix_ms() > grant.expires_unix_ms {
        return Err(HelperError::GrantExpired);
    }

    match &grant.operation {
        PrivilegedOperation::InstallReviewedPackage {
            package_name,
            version,
        } => {
            if !is_safe_token(package_name) || !is_safe_token(version) {
                return Err(HelperError::InvalidTarget(
                    "package name/version contains unsafe characters".to_string(),
                ));
            }
        }
        PrivilegedOperation::ToggleNetworkInterface { interface, .. } => {
            if !is_safe_token(interface) {
                return Err(HelperError::InvalidTarget(
                    "interface name contains unsafe characters".to_string(),
                ));
            }
        }
    }

    let recomputed = compute_system_grant_digest(
        &grant.grant_id,
        actual_caller_uid,
        &grant.operation,
        grant.expires_unix_ms,
    );
    if !constant_time_eq(recomputed.as_bytes(), grant.approved_digest.as_bytes()) {
        return Err(HelperError::DigestMismatch);
    }

    Ok(format!("authorized:{}", grant.operation.canonical_repr()))
}

fn is_safe_token(s: &str) -> bool {
    !s.is_empty()
        && s.bytes().all(|b| {
            b.is_ascii_alphanumeric()
                || b == b'-'
                || b == b'_'
                || b == b'.'
                || b == b'+'
                || b == b'~'
        })
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
    if a.len() != b.len() {
        return false;
    }
    let mut diff = 0u8;
    for (&x, &y) in a.iter().zip(b.iter()) {
        diff |= x ^ y;
    }
    diff == 0
}
