//! Policy boundary for Phase 1 `workspace.open_sample` action.

use std::fmt;
use std::fs;
use std::path::{Path, PathBuf};

use crate::sha256::file_sha256_hex;

/// Supported Phase 1 operation name.
pub const OP_OPEN_SAMPLE: &str = "workspace.open_sample";

/// Allowed Phase 1 fixture identifier.
pub const ALLOWED_FIXTURE_ID: &str = "sample.txt";

/// Typed request for the Phase 1 reversible desktop action.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OpenSampleRequest {
    pub operation: String,
    pub fixture_id: String,
    pub request_id: String,
    pub dry_run: bool,
}

/// Validated target bound strictly to the canonical sample fixture.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ValidatedFixtureTarget {
    pub canonical_path: PathBuf,
    pub sha256: String,
    pub filename: String,
}

/// Explicit machine-readable failure codes for policy rejection.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PolicyError {
    EmptyRequestId,
    InvalidOperation(String),
    UnauthorizedTarget(String),
    FixtureMissingOrCorrupt(String),
}

impl PolicyError {
    /// Returns the contract error code string.
    pub fn code(&self) -> &'static str {
        match self {
            Self::EmptyRequestId => "EMPTY_REQUEST_ID",
            Self::InvalidOperation(_) => "INVALID_OPERATION",
            Self::UnauthorizedTarget(_) => "UNAUTHORIZED_TARGET",
            Self::FixtureMissingOrCorrupt(_) => "FIXTURE_MISSING_OR_CORRUPT",
        }
    }
}

impl fmt::Display for PolicyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyRequestId => write!(f, "request_id must not be empty"),
            Self::InvalidOperation(op) => write!(f, "unsupported operation: {op}"),
            Self::UnauthorizedTarget(target) => {
                write!(
                    f,
                    "target is outside allowed Phase 1 fixture policy: {target}"
                )
            }
            Self::FixtureMissingOrCorrupt(msg) => write!(f, "fixture check failed: {msg}"),
        }
    }
}

/// Validates and binds `workspace.open_sample` exclusively to `fixtures_dir/sample.txt`.
pub fn validate_open_sample_request(
    request: &OpenSampleRequest,
    fixtures_dir: &Path,
) -> Result<ValidatedFixtureTarget, PolicyError> {
    if request.request_id.trim().is_empty() {
        return Err(PolicyError::EmptyRequestId);
    }
    if request.operation != OP_OPEN_SAMPLE {
        return Err(PolicyError::InvalidOperation(request.operation.clone()));
    }
    if request.fixture_id != ALLOWED_FIXTURE_ID
        || request.fixture_id.contains('/')
        || request.fixture_id.contains('\\')
        || request.fixture_id.contains("..")
    {
        return Err(PolicyError::UnauthorizedTarget(request.fixture_id.clone()));
    }

    let canonical_fixtures = fs::canonicalize(fixtures_dir)
        .map_err(|e| PolicyError::FixtureMissingOrCorrupt(format!("fixtures dir invalid: {e}")))?;
    let candidate = canonical_fixtures.join(ALLOWED_FIXTURE_ID);
    let canonical_file = fs::canonicalize(&candidate).map_err(|e| {
        PolicyError::FixtureMissingOrCorrupt(format!("sample fixture unreadable: {e}"))
    })?;

    if !canonical_file.starts_with(&canonical_fixtures) {
        return Err(PolicyError::UnauthorizedTarget(
            "symlink escapes fixtures directory".to_string(),
        ));
    }
    let meta = fs::metadata(&canonical_file)
        .map_err(|e| PolicyError::FixtureMissingOrCorrupt(format!("metadata failed: {e}")))?;
    if !meta.is_file() || meta.len() == 0 {
        return Err(PolicyError::FixtureMissingOrCorrupt(
            "sample fixture must be a non-empty regular file".to_string(),
        ));
    }

    let sha256 = file_sha256_hex(&canonical_file)
        .map_err(|e| PolicyError::FixtureMissingOrCorrupt(format!("digest failed: {e}")))?;

    Ok(ValidatedFixtureTarget {
        canonical_path: canonical_file,
        sha256,
        filename: ALLOWED_FIXTURE_ID.to_string(),
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(tag: &str) -> PathBuf {
        let nanos = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_nanos())
            .unwrap_or(0);
        let dir = std::env::temp_dir().join(format!("friday-policy-{tag}-{nanos}"));
        fs::create_dir_all(&dir).expect("create temp dir");
        dir
    }

    #[test]
    fn rejects_traversal_and_unknown_operations() {
        let dir = temp_dir("neg");
        fs::write(dir.join("sample.txt"), b"ok\n").expect("write fixture");

        let bad_op = OpenSampleRequest {
            operation: "shell.exec".into(),
            fixture_id: "sample.txt".into(),
            request_id: "r1".into(),
            dry_run: true,
        };
        assert_eq!(
            validate_open_sample_request(&bad_op, &dir)
                .unwrap_err()
                .code(),
            "INVALID_OPERATION"
        );

        let traversal = OpenSampleRequest {
            operation: OP_OPEN_SAMPLE.into(),
            fixture_id: "../etc/passwd".into(),
            request_id: "r2".into(),
            dry_run: true,
        };
        assert_eq!(
            validate_open_sample_request(&traversal, &dir)
                .unwrap_err()
                .code(),
            "UNAUTHORIZED_TARGET"
        );

        let empty_id = OpenSampleRequest {
            operation: OP_OPEN_SAMPLE.into(),
            fixture_id: "sample.txt".into(),
            request_id: "   ".into(),
            dry_run: true,
        };
        assert_eq!(
            validate_open_sample_request(&empty_id, &dir)
                .unwrap_err()
                .code(),
            "EMPTY_REQUEST_ID"
        );

        let _ = fs::remove_dir_all(dir);
    }
}
