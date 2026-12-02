//! A small blocking client for the Medivy public API v1: bearer auth, cursor
//! paging, `Retry-After` handling and the v1 error body.

use std::{thread, time::Duration};

use reqwest::{StatusCode, blocking::Client as Http, header::RETRY_AFTER};
use serde::de::DeserializeOwned;

use crate::models::{Envelope, ErrorEnvelope, Page};

/// Retries after a 429 / 503 before giving up.
const MAX_RETRIES: u32 = 3;
/// Never sleep longer than this for one `Retry-After`.
const MAX_WAIT_SECS: u64 = 60;

#[derive(Debug, thiserror::Error)]
pub enum ApiError {
    /// The documented error body: `{ error: { code, message, requestId } }`.
    #[error("{code}: {message} (requestId {request_id})")]
    Api {
        status: u16,
        code: String,
        message: String,
        request_id: String,
    },
    #[error("transport error: {0}")]
    Transport(#[from] reqwest::Error),
}

impl ApiError {
    /// Switch on `code`, never on `message`.
    pub fn code(&self) -> Option<&str> {
        match self {
            ApiError::Api { code, .. } => Some(code),
            ApiError::Transport(_) => None,
        }
    }

    /// The key (or its user) may not read this endpoint. The digest skips that
    /// section instead of failing: `insufficient_scope` is a missing key scope,
    /// `forbidden` a missing user permission, `feature_disabled` a module the
    /// organization switched off.
    pub fn is_access_denied(&self) -> bool {
        matches!(
            self.code(),
            Some("insufficient_scope" | "forbidden" | "feature_disabled")
        )
    }
}

pub struct Client {
    http: Http,
    base_url: String,
    api_key: String,
}

impl Client {
    pub fn new(base_url: &str, api_key: &str) -> Result<Self, ApiError> {
        Ok(Self {
            http: Http::builder().timeout(Duration::from_secs(30)).build()?,
            base_url: base_url.trim_end_matches('/').to_string(),
            api_key: api_key.to_string(),
        })
    }

    /// GET a single record or report: unwraps `{ "data": ... }`.
    pub fn get<T: DeserializeOwned>(
        &self,
        path: &str,
        query: &[(&str, String)],
    ) -> Result<T, ApiError> {
        Ok(self.send::<Envelope<T>>(path, query)?.data)
    }

    /// GET a list that is not paged (`nextCursor` is always null), e.g. the
    /// open POS shifts. Sending `limit` there would be an unknown parameter.
    pub fn get_list<T: DeserializeOwned>(
        &self,
        path: &str,
        query: &[(&str, String)],
    ) -> Result<Vec<T>, ApiError> {
        Ok(self.send::<Page<T>>(path, query)?.data)
    }

    /// GET every page of a list. `limit` and the filters must stay identical
    /// from page to page: a cursor is bound to the filters it was issued for.
    pub fn get_all<T: DeserializeOwned>(
        &self,
        path: &str,
        query: &[(&str, String)],
    ) -> Result<Vec<T>, ApiError> {
        let mut rows = Vec::new();
        let mut cursor: Option<String> = None;
        loop {
            let mut q = query.to_vec();
            q.push(("limit", "100".into()));
            if let Some(c) = &cursor {
                q.push(("cursor", c.clone()));
            }
            let page: Page<T> = self.send(path, &q)?;
            rows.extend(page.data);
            match page.next_cursor {
                Some(next) => cursor = Some(next),
                None => return Ok(rows), // `nextCursor: null` = last page
            }
        }
    }

    fn send<T: DeserializeOwned>(
        &self,
        path: &str,
        query: &[(&str, String)],
    ) -> Result<T, ApiError> {
        let url = format!("{}{path}", self.base_url);
        let mut retries = 0;
        loop {
            let resp = self
                .http
                .get(&url)
                .bearer_auth(&self.api_key)
                .query(query)
                .send()?;
            let status = resp.status();
            if status.is_success() {
                return Ok(resp.json()?);
            }

            // 429 `rate_limited` (reads 300/60 s, reports 10/60 s) and 503
            // `service_unavailable` say how long to wait in `Retry-After`.
            let retry_after = resp
                .headers()
                .get(RETRY_AFTER)
                .and_then(|v| v.to_str().ok())
                .and_then(|v| v.trim().parse::<u64>().ok());
            let wait = match (status, retry_after) {
                (_, Some(secs)) => Some(secs),
                (StatusCode::TOO_MANY_REQUESTS, None) => Some(5),
                _ => None,
            };
            let retryable = status == StatusCode::TOO_MANY_REQUESTS
                || status == StatusCode::SERVICE_UNAVAILABLE;
            if let (true, Some(secs)) = (retryable && retries < MAX_RETRIES, wait) {
                let secs = secs.min(MAX_WAIT_SECS);
                eprintln!("{status} on {path}: retrying in {secs}s");
                thread::sleep(Duration::from_secs(secs));
                retries += 1;
                continue;
            }

            let header_id = resp
                .headers()
                .get("x-request-id")
                .and_then(|v| v.to_str().ok())
                .unwrap_or("unknown")
                .to_string();
            let err = match resp.json::<ErrorEnvelope>() {
                Ok(e) => ApiError::Api {
                    status: status.as_u16(),
                    code: e.error.code,
                    message: e.error.message,
                    request_id: e.error.request_id.unwrap_or(header_id),
                },
                Err(_) => ApiError::Api {
                    status: status.as_u16(),
                    code: "unexpected_response".into(),
                    message: format!("HTTP {status} without a v1 error body"),
                    request_id: header_id,
                },
            };
            return Err(err);
        }
    }
}
