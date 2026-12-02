//! Optional delivery to a Slack incoming webhook. The webhook URL is a secret:
//! it comes from `SLACK_WEBHOOK_URL`, never from the repository.

use anyhow::{Result, bail};
use serde_json::{Value, json};

/// Slack rejects a section block longer than 3000 characters.
const MAX_SECTION_CHARS: usize = 2900;

/// `title` becomes the header block, `text` a code block so columns line up.
/// The top-level `text` is the notification fallback.
pub fn payload(title: &str, text: &str) -> Value {
    let body: String = text.chars().take(MAX_SECTION_CHARS).collect();
    json!({
        "text": title,
        "blocks": [
            { "type": "header", "text": { "type": "plain_text", "text": title } },
            { "type": "section", "text": { "type": "mrkdwn", "text": format!("```{body}```") } },
        ],
    })
}

pub fn post(webhook_url: &str, payload: &Value) -> Result<()> {
    let resp = reqwest::blocking::Client::new()
        .post(webhook_url)
        .json(payload)
        .send()?;
    if !resp.status().is_success() {
        bail!("Slack webhook answered {}", resp.status());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn payload_has_header_and_code_block() {
        let p = payload("Daily digest, 2026-12-01", "Revenue\n  Rp 1");
        assert_eq!(p["text"], "Daily digest, 2026-12-01");
        assert_eq!(p["blocks"][0]["type"], "header");
        assert_eq!(p["blocks"][0]["text"]["text"], "Daily digest, 2026-12-01");
        assert_eq!(p["blocks"][1]["type"], "section");
        assert_eq!(p["blocks"][1]["text"]["text"], "```Revenue\n  Rp 1```");
    }

    #[test]
    fn long_digest_is_truncated_to_slacks_limit() {
        let p = payload("t", &"x".repeat(5000));
        let text = p["blocks"][1]["text"]["text"].as_str().unwrap();
        assert!(text.chars().count() <= 3000);
    }
}
