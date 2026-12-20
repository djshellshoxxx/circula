//! API-065 exports. Creation, status and download require separate calls.
//! Keep the authenticated server as the sole authority on download access.
use super::CirculaClient;
use crate::{
    parse_api_response, validate_path_segment, ApiResult, ClientError, HttpMethod, IdempotencyKey,
    Transport,
};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use zeroize::Zeroizing;

/// Requested data. Callers must choose a scope explicitly.
#[derive(Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ExportScope {
    /// The current member's own data.
    Mine,
    /// Network ledger.
    Ledger,
    /// Network membership.
    Members,
    /// Network audit records.
    Audit,
    /// Full network export.
    Full,
}

/// Format of the files inside the ZIP archive.
#[derive(Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ExportFormat {
    /// JSON documents.
    Json,
    /// CSV tables.
    Csv,
}

/// Export metadata. The SDK reconstructs the download path from the validated
/// ID on the configured server, ignoring any server-provided URL.
#[derive(Deserialize)]
pub struct ExportJob {
    /// Caller-owned job identifier.
    pub id: String,
    /// Authorized data scope.
    pub scope: ExportScope,
    /// Archive content format.
    pub format: ExportFormat,
    /// Only complete jobs are eligible for download.
    pub status: String,
    /// Server creation timestamp.
    pub created_at: String,
    /// Server expiration timestamp.
    pub expires_at: String,
    /// Lowercase SHA-256 of the archive.
    pub sha256: Option<String>,
    /// Archive length.
    pub bytes: u64,
    /// Server-reported failure.
    pub error: Option<String>,
}

/// Verified archive. The buffer is cleared on drop and has no Debug rendering.
pub struct ExportArchive(Zeroizing<Vec<u8>>);

impl ExportArchive {
    /// Borrow the ZIP bytes for explicitly authorized processing.
    pub fn as_bytes(&self) -> &[u8] {
        &self.0
    }
}

impl<T: Transport> CirculaClient<T> {
    /// Request a specific export. No archive is downloaded by this method.
    pub fn create_export(
        &self,
        scope: ExportScope,
        format: ExportFormat,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ExportJob>, ClientError> {
        #[derive(Serialize)]
        struct Request {
            scope: ExportScope,
            format: ExportFormat,
        }
        let request = self
            .scoped_builder(HttpMethod::Post, "/exports")?
            .idempotency_key(key)
            .json_body(&Request { scope, format })?;
        let result = self.execute::<ExportJob>(request)?;
        if result.data.scope != scope || result.data.format != format {
            return Err(ClientError::InvalidResponse(
                "unexpected export scope or format".into(),
            ));
        }
        Ok(result)
    }

    /// Read metadata for one caller-owned job.
    pub fn get_export(&self, id: &str) -> Result<ApiResult<ExportJob>, ClientError> {
        let path = format!("/exports/{}", validate_path_segment(id)?);
        let result = self.execute::<ExportJob>(self.scoped_builder(HttpMethod::Get, &path)?)?;
        if result.data.id != id {
            return Err(ClientError::InvalidResponse("unexpected export ID".into()));
        }
        Ok(result)
    }

    /// Fetch a complete export within an explicit byte budget. Configure the
    /// transport's response limit too, since it buffers the response before validation.
    pub fn download_export(
        &self,
        job: &ExportJob,
        max_bytes: usize,
    ) -> Result<ExportArchive, ClientError> {
        if job.status != "complete"
            || job.error.is_some()
            || job.bytes == 0
            || job.bytes > max_bytes as u64
        {
            return Err(ClientError::InvalidRequest(
                "export unavailable or exceeds byte budget".into(),
            ));
        }
        let digest = job
            .sha256
            .as_deref()
            .filter(|s| {
                s.len() == 64
                    && s.bytes()
                        .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
            })
            .ok_or_else(|| {
                ClientError::InvalidResponse("missing or invalid export digest".into())
            })?;
        let path = format!("/exports/{}/artefact", validate_path_segment(&job.id)?);
        let req = self
            .scoped_builder(HttpMethod::Get, &path)?
            .header("Accept", "application/zip, application/problem+json")?
            .build()?;
        let mut response = self.transport.send(&req)?;
        if !(200..300).contains(&response.status) {
            parse_api_response::<()>(response)?;
            return Err(ClientError::InvalidResponse(
                "unexpected export status".into(),
            ));
        }
        let bytes = Zeroizing::new(std::mem::take(&mut response.body));
        if response.status != 200
            || bytes.len() as u64 != job.bytes
            || !response
                .header("Content-Type")
                .is_some_and(|v| v.eq_ignore_ascii_case("application/zip"))
            || response.header("X-Content-SHA256") != Some(digest)
            || format!("{:x}", Sha256::digest(bytes.as_slice())) != digest
        {
            return Err(ClientError::InvalidResponse(
                "export metadata or content mismatch".into(),
            ));
        }
        Ok(ExportArchive(bytes))
    }
}
