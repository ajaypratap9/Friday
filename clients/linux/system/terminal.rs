//! Bounded, isolated project command execution with fixed argv vectors,
//! scrubbed environment, wall-clock timeout, and output secret redaction.

use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

/// Allowlisted bounded project operations (never `sh -c` arbitrary command strings).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum BoundedProjectOp {
    ProjectTest,
    ProjectGitStatus,
}

/// Limits enforced on bounded project execution.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CommandBounds {
    pub timeout_ms: u64,
    pub max_output_bytes: usize,
}

impl Default for CommandBounds {
    fn default() -> Self {
        Self {
            timeout_ms: 10_000,
            max_output_bytes: 32 * 1024,
        }
    }
}

/// Sanitized result of running a bounded project check in an isolated copy.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BoundedCommandReport {
    pub operation: String,
    pub isolated_workdir: PathBuf,
    pub exit_code: Option<i32>,
    pub timed_out: bool,
    pub output_truncated: bool,
    pub sanitized_output: String,
}

/// Runs `op` inside an isolated copy of `project_dir` under `scratch_copy_dir` using fixed argv vectors,
/// stripped secret env vars, bounded runtime, and redacted output (`P06-03`).
pub fn run_bounded_project_command(
    op: BoundedProjectOp,
    project_dir: &Path,
    scratch_copy_dir: &Path,
    bounds: CommandBounds,
) -> Result<BoundedCommandReport, String> {
    if !project_dir.is_dir() {
        return Err(format!(
            "project directory missing: {}",
            project_dir.display()
        ));
    }
    copy_dir_recursive(project_dir, scratch_copy_dir)?;

    let (program, args, op_name): (&str, Vec<&str>, &str) = match op {
        BoundedProjectOp::ProjectTest => {
            if scratch_copy_dir.join("run_test.py").is_file() {
                ("python3", vec!["run_test.py"], "project.test")
            } else if scratch_copy_dir.join("Cargo.toml").is_file() {
                ("cargo", vec!["test", "--offline"], "project.test")
            } else {
                return Err(
                    "no supported deterministic test runner found in isolated project copy"
                        .to_string(),
                );
            }
        }
        BoundedProjectOp::ProjectGitStatus => {
            ("git", vec!["status", "--porcelain"], "project.git_status")
        }
    };

    let mut cmd = Command::new(program);
    cmd.args(&args)
        .current_dir(scratch_copy_dir)
        .env_clear()
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());

    // Pass only minimal non-secret environment variables.
    if let Ok(path) = std::env::var("PATH") {
        cmd.env("PATH", path);
    }
    cmd.env("LANG", "C.UTF-8");
    cmd.env("HOME", scratch_copy_dir);

    let mut child = cmd.spawn().map_err(|e| format!("spawn {program}: {e}"))?;
    let start = Instant::now();
    let deadline = Duration::from_millis(bounds.timeout_ms);
    let mut timed_out = false;

    loop {
        match child.try_wait().map_err(|e| e.to_string())? {
            Some(_) => break,
            None if start.elapsed() >= deadline => {
                timed_out = true;
                let _ = child.kill();
                break;
            }
            None => std::thread::sleep(Duration::from_millis(20)),
        }
    }

    let output = child.wait_with_output().map_err(|e| e.to_string())?;
    let mut combined = String::from_utf8_lossy(&output.stdout).to_string();
    let stderr = String::from_utf8_lossy(&output.stderr);
    if !stderr.is_empty() {
        if !combined.is_empty() {
            combined.push('\n');
        }
        combined.push_str(&stderr);
    }

    let mut truncated = false;
    if combined.len() > bounds.max_output_bytes {
        combined.truncate(bounds.max_output_bytes);
        truncated = true;
    }

    Ok(BoundedCommandReport {
        operation: op_name.to_string(),
        isolated_workdir: scratch_copy_dir.to_path_buf(),
        exit_code: output.status.code(),
        timed_out,
        output_truncated: truncated,
        sanitized_output: sanitize_command_output(&combined),
    })
}

/// Redacts common credential/secret patterns from bounded command failure reports.
pub fn sanitize_command_output(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    for line in raw.lines() {
        let lower = line.to_ascii_lowercase();
        if lower.contains("aiza")
            || lower.contains("gsk_")
            || lower.contains("authorization: bearer")
            || lower.contains("api_key=")
            || lower.contains("secret=")
            || lower.contains("-----begin ")
        {
            out.push_str("[REDACTED_SENSITIVE_LINE]\n");
        } else {
            out.push_str(line);
            out.push('\n');
        }
    }
    out
}

fn copy_dir_recursive(src: &Path, dst: &Path) -> Result<(), String> {
    if dst.exists() {
        fs::remove_dir_all(dst).map_err(|e| e.to_string())?;
    }
    fs::create_dir_all(dst).map_err(|e| e.to_string())?;
    for entry in fs::read_dir(src).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        let file_type = entry.file_type().map_err(|e| e.to_string())?;
        let dest_path = dst.join(entry.file_name());
        if file_type.is_dir() {
            copy_dir_recursive(&entry.path(), &dest_path)?;
        } else if file_type.is_file() {
            fs::copy(entry.path(), &dest_path).map_err(|e| e.to_string())?;
        }
    }
    Ok(())
}
