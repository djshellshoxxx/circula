//! Cursor walking for every paginated `/api/v1` operation (CPS-017 §2.3).

use crate::error::ClientError;
use crate::request::ApiResult;
use crate::types::{Page, PageCursor};

/// Iterator over the pages of one listing. Build it with [`pages`].
pub struct Pages<F> {
    fetch: F,
    cursor: Option<PageCursor>,
    done: bool,
}

/// Follows `next_cursor` until the server returns none.
///
/// `fetch` receives the cursor to send, which makes this work with any listing
/// call and its filters. A short or empty page does not end the walk. The
/// first error ends it, as does a server that repeats the cursor it was just
/// sent.
///
/// ```no_run
/// # use circula_client::{pages, CirculaClient, ClientError, Http1Transport};
/// # fn demo(client: &CirculaClient<Http1Transport>) -> Result<(), ClientError> {
/// for page in pages(|cursor| client.list_listings(cursor, Some(100))) {
///     for listing in page?.items {
///         println!("{}", listing.title);
///     }
/// }
/// # Ok(())
/// # }
/// ```
pub fn pages<T, F>(fetch: F) -> Pages<F>
where
    F: FnMut(Option<&PageCursor>) -> Result<ApiResult<Page<T>>, ClientError>,
{
    Pages {
        fetch,
        cursor: None,
        done: false,
    }
}

impl<T, F> Iterator for Pages<F>
where
    F: FnMut(Option<&PageCursor>) -> Result<ApiResult<Page<T>>, ClientError>,
{
    type Item = Result<Page<T>, ClientError>;

    fn next(&mut self) -> Option<Self::Item> {
        if self.done {
            return None;
        }
        let page = match (self.fetch)(self.cursor.as_ref()) {
            Ok(result) => result.data,
            Err(err) => {
                self.done = true;
                return Some(Err(err));
            }
        };
        if page.next_cursor.is_some() && page.next_cursor == self.cursor {
            self.done = true;
            return Some(Err(ClientError::InvalidResponse(
                "server repeated the pagination cursor".into(),
            )));
        }
        self.cursor.clone_from(&page.next_cursor);
        self.done = self.cursor.is_none();
        Some(Ok(page))
    }
}

/// Collects every item of a listing within a request budget of `max_pages`.
///
/// Returns an error, and no partial list, if more pages remain after the
/// budget is spent.
pub fn collect_all<T, F>(fetch: F, max_pages: usize) -> Result<Vec<T>, ClientError>
where
    F: FnMut(Option<&PageCursor>) -> Result<ApiResult<Page<T>>, ClientError>,
{
    let mut walk = pages(fetch);
    let mut items = Vec::new();
    for page in walk.by_ref().take(max_pages) {
        items.extend(page?.items);
    }
    if !walk.done {
        return Err(ClientError::InvalidRequest(
            "pagination page budget exhausted".into(),
        ));
    }
    Ok(items)
}
