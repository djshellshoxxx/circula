//! API-065 exports. Creation, status and download require separate calls.
//! Keep the authenticated server as the sole authority on download access.
use super::CirculaClient;
use crate::{
    parse_api_response, validate_path_segment, ApiResult, ClientError, HttpMethod, HttpResponse,
    IdempotencyKey, Transport,
};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use zeroize::{Zeroize, Zeroizing};

pub use circula_core::export::{ExportFormat, ExportScope};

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
        let result = self.decode_export(request, 201)?;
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
        let result = self.decode_export(self.scoped_builder(HttpMethod::Get, &path)?, 200)?;
        if result.data.id != id {
            return Err(ClientError::InvalidResponse("unexpected export ID".into()));
        }
        Ok(result)
    }

    fn decode_export(
        &self,
        request: crate::RequestBuilder,
        expected_status: u16,
    ) -> Result<ApiResult<ExportJob>, ClientError> {
        let mut response = self.transport.send(&request.build()?)?;
        if (200..300).contains(&response.status)
            && (response.status != expected_status
                || !single_header(&response, "Content-Type")?.is_some_and(|value| {
                    media_type(value).eq_ignore_ascii_case("application/json")
                }))
        {
            response.body.zeroize();
            return Err(ClientError::InvalidResponse(
                "unexpected export metadata response".into(),
            ));
        }
        let result = parse_export_response::<ExportJob>(response)?;
        validate_path_segment(&result.data.id)
            .map_err(|_| ClientError::InvalidResponse("invalid export job ID".into()))?;
        Ok(result)
    }

    /// Fetch a complete export within an explicit byte budget.
    ///
    /// The built-in transport enforces the advertised archive size during
    /// receipt. Custom transports can enforce the same limit by implementing
    /// [`Transport::send_with_success_limit`].
    pub fn download_export(
        &self,
        job: &ExportJob,
        max_bytes: usize,
    ) -> Result<ExportArchive, ClientError> {
        let size = usize::try_from(job.bytes)
            .ok()
            .filter(|size| (1..=max_bytes).contains(size))
            .filter(|_| job.status == "complete" && job.error.is_none())
            .ok_or_else(|| {
                ClientError::InvalidRequest("export unavailable or exceeds byte budget".into())
            })?;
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
        let mut response = self.transport.send_with_success_limit(&req, size)?;
        if !(200..300).contains(&response.status) {
            parse_export_response::<()>(response)?;
            return Err(ClientError::InvalidResponse(
                "unexpected export status".into(),
            ));
        }
        let bytes = Zeroizing::new(std::mem::take(&mut response.body));
        let content_length = single_header(&response, "Content-Length")?;
        if response.status != 200
            || bytes.len() != size
            || !single_header(&response, "Content-Type")?
                .is_some_and(|value| value.eq_ignore_ascii_case("application/zip"))
            || single_header(&response, "X-Content-SHA256")? != Some(digest)
            || content_length.is_some_and(|value| {
                !value.bytes().all(|byte| byte.is_ascii_digit())
                    || value.parse::<usize>().ok() != Some(size)
            })
            || format!("{:x}", Sha256::digest(bytes.as_slice())) != digest
        {
            return Err(ClientError::InvalidResponse(
                "export metadata or content mismatch".into(),
            ));
        }
        Ok(ExportArchive(bytes))
    }
}

fn single_header<'a>(
    response: &'a HttpResponse,
    name: &str,
) -> Result<Option<&'a str>, ClientError> {
    let mut values = response
        .headers
        .iter()
        .filter(|(key, _)| key.eq_ignore_ascii_case(name))
        .map(|(_, value)| value.trim_matches([' ', '\t']));
    let value = values.next();
    if values.next().is_some() {
        return Err(ClientError::InvalidResponse(format!(
            "duplicate export response header {name}"
        )));
    }
    Ok(value)
}

fn media_type(value: &str) -> &str {
    value
        .split(';')
        .next()
        .unwrap_or("")
        .trim_matches([' ', '\t'])
}

fn parse_export_response<T: serde::de::DeserializeOwned>(
    mut response: HttpResponse,
) -> Result<ApiResult<T>, ClientError> {
    if !(200..300).contains(&response.status) && !response.is_problem_json() {
        response.body.zeroize();
    }
    parse_api_response(response)
}
