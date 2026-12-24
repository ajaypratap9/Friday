//! Minimal JSON formatting helpers with strict escaping and zero external crates.

use std::fmt::Write as _;

/// Escapes `input` as a JSON string literal including surrounding quotes.
pub fn quote(input: &str) -> String {
    let mut out = String::with_capacity(input.len() + 2);
    out.push('"');
    for ch in input.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => {
                let _ = write!(out, "\\u{:04x}", c as u32);
            }
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

/// Formats an optional string as either JSON string or `null`.
pub fn opt_str(value: Option<&str>) -> String {
    match value {
        Some(v) => quote(v),
        None => "null".to_string(),
    }
}

/// Unescapes and reads a single top-level string field value from simple JSON text.
pub fn extract_string_field(json_text: &str, key: &str) -> Option<String> {
    let pattern = format!("\"{key}\"");
    let idx = json_text.find(&pattern)?;
    let rest = &json_text[idx + pattern.len()..];
    let colon = rest.find(':')?;
    let after_colon = rest[colon + 1..].trim_start();
    if !after_colon.starts_with('"') {
        return None;
    }
    let mut out = String::new();
    let mut chars = after_colon[1..].chars();
    while let Some(c) = chars.next() {
        match c {
            '"' => return Some(out),
            '\\' => match chars.next()? {
                '"' => out.push('"'),
                '\\' => out.push('\\'),
                'n' => out.push('\n'),
                'r' => out.push('\r'),
                't' => out.push('\t'),
                other => out.push(other),
            },
            other => out.push(other),
        }
    }
    None
}

/// Extracts a `u64` numeric field from JSON text.
pub fn extract_u64_field(json_text: &str, key: &str) -> Option<u64> {
    let pattern = format!("\"{key}\"");
    let idx = json_text.find(&pattern)?;
    let rest = &json_text[idx + pattern.len()..];
    let colon = rest.find(':')?;
    let after_colon = rest[colon + 1..].trim_start();
    let digits: String = after_colon
        .chars()
        .take_while(|c| c.is_ascii_digit())
        .collect();
    if digits.is_empty() {
        None
    } else {
        digits.parse().ok()
    }
}

/// Extracts a boolean field from JSON text.
pub fn extract_bool_field(json_text: &str, key: &str) -> Option<bool> {
    let pattern = format!("\"{key}\"");
    let idx = json_text.find(&pattern)?;
    let rest = &json_text[idx + pattern.len()..];
    let colon = rest.find(':')?;
    let after_colon = rest[colon + 1..].trim_start();
    if after_colon.starts_with("true") {
        Some(true)
    } else if after_colon.starts_with("false") {
        Some(false)
    } else {
        None
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn quote_escapes_control_and_special_chars() {
        assert_eq!(quote("a\"b\\c\n"), "\"a\\\"b\\\\c\\n\"");
    }

    #[test]
    fn extracts_fields_cleanly() {
        let sample = r#"{"request_id":"req-1","timestamp_ms":42,"simulated":true}"#;
        assert_eq!(
            extract_string_field(sample, "request_id").as_deref(),
            Some("req-1")
        );
        assert_eq!(extract_u64_field(sample, "timestamp_ms"), Some(42));
        assert_eq!(extract_bool_field(sample, "simulated"), Some(true));
    }
}
