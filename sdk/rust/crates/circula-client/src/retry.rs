//! Opt-in, bounded retry of one unchanged request (CPS-017 §3.1 and §6).
//!
//! No client method retries on its own. The closure given to
//! [`RetryPolicy::run`] must send the same request every time, so create the
//! [`crate::IdempotencyKey`] and body outside it.

use std::thread;
use std::time::Duration;

use crate::error::{ClientError, ErrorCode};

/// Attempt and delay bounds for [`RetryPolicy::run`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct RetryPolicy {
    /// Total attempts including the first. Zero behaves as one.
    pub max_attempts: u32,
    /// Delay before the second attempt when there is no `Retry-After`. It
    /// doubles on each later attempt.
    pub base_delay: Duration,
    /// Longest wait allowed. A longer `Retry-After` ends the retries and
    /// returns the error, so the server's delay is never cut short.
    pub max_delay: Duration,
    /// Also retry transport failures and `internal-error`, where the server
    /// may already have committed. Enable only for reads and for writes that
    /// carry an idempotency key.
    pub retry_uncertain: bool,
}

impl Default for RetryPolicy {
    fn default() -> Self {
        Self {
            max_attempts: 4,
            base_delay: Duration::from_millis(500),
            max_delay: Duration::from_secs(60),
            retry_uncertain: false,
        }
    }
}

impl RetryPolicy {
    /// Runs `operation`, sleeping the current thread between attempts.
    ///
    /// Retries problem responses for which [`ClientError::is_retryable`] holds.
    /// Non-problem HTTP errors are never retried. Returns the last error.
    pub fn run<R>(
        &self,
        operation: impl FnMut() -> Result<R, ClientError>,
    ) -> Result<R, ClientError> {
        self.run_with_sleep(thread::sleep, operation)
    }

    /// Like [`Self::run`] with a caller-supplied wait, for hosts that schedule
    /// their own delays.
    pub fn run_with_sleep<R>(
        &self,
        mut sleep: impl FnMut(Duration),
        mut operation: impl FnMut() -> Result<R, ClientError>,
    ) -> Result<R, ClientError> {
        let mut attempt = 1;
        loop {
            let err = match operation() {
                Ok(value) => return Ok(value),
                Err(err) => err,
            };
            match self.delay_after(&err, attempt) {
                Some(delay) if attempt < self.max_attempts => sleep(delay),
                _ => return Err(err),
            }
            attempt += 1;
        }
    }

    /// The wait before another attempt, or `None` if `err` must be returned.
    fn delay_after(&self, err: &ClientError, attempt: u32) -> Option<Duration> {
        let uncertain = matches!(err, ClientError::Transport(_))
            || err.error_code() == Some(&ErrorCode::InternalError);
        if !(err.is_retryable() || self.retry_uncertain && uncertain) {
            return None;
        }
        let retry_after = err
            .problem()
            .and_then(|problem| problem.retry_after.as_deref())
            .and_then(|value| value.parse().ok())
            .map(Duration::from_secs);
        match retry_after {
            Some(wait) => (wait <= self.max_delay).then_some(wait),
            None => {
                let factor = 2_u32.saturating_pow(attempt - 1);
                Some(self.base_delay.saturating_mul(factor).min(self.max_delay))
            }
        }
    }
}
