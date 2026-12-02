//! Builds the digest: one call group per section, each degrading on its own.

use chrono::NaiveDate;
use serde::Serialize;

use crate::{
    client::{ApiError, Client},
    models::*,
};

/// What to digest. `from`..`to` are whole LOCAL days in the organization's
/// timezone (see `window::validate`).
pub struct Options {
    pub outlet: Option<String>,
    pub from: NaiveDate,
    pub to: NaiveDate,
    /// Force one IANA zone for the whole request (`?timezone=`); `None` = the
    /// organization's zone, which the reports echo back.
    pub timezone: Option<String>,
    pub expiring_days: u32,
    pub top: usize,
}

/// A section either has data or says why not. A key without the scope for one
/// area still gets the rest of the digest.
#[derive(Debug, Serialize)]
#[serde(tag = "status", rename_all = "camelCase")]
pub enum Section<T> {
    Available { data: T },
    Unavailable { reason: String },
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Digest {
    pub from: NaiveDate,
    pub to: NaiveDate,
    pub outlet: Option<String>,
    /// The `timezone` the reports answered with.
    pub timezone: Option<String>,
    pub revenue: Section<RevenueTotals>,
    pub sales: Section<SalesTotals>,
    /// Product performance is a rolling window ending now, not calendar days.
    pub top_sellers: Section<Vec<TopSeller>>,
    pub expiring_days: u32,
    pub expiring_batches: Section<Vec<Batch>>,
    pub low_stock: Section<Vec<StockLevel>>,
    pub open_shifts: Section<Vec<Shift>>,
}

pub fn build(client: &Client, o: &Options) -> Result<Digest, ApiError> {
    let days = (o.to - o.from).num_days() + 1;
    // Filters shared by the reports; `from`/`to` are required by them.
    let mut report_q = vec![("from", o.from.to_string()), ("to", o.to.to_string())];
    let mut outlet_q = vec![];
    if let Some(id) = &o.outlet {
        report_q.push(("outletId", id.clone()));
        outlet_q.push(("outletId", id.clone()));
    }
    if let Some(tz) = &o.timezone {
        report_q.push(("timezone", tz.clone()));
    }

    // reports:read
    let revenue: Result<RevenueReport, _> = client.get("/v1/reports/revenue", &report_q);
    let timezone = revenue.as_ref().ok().and_then(|r| r.timezone.clone());
    let sales: Result<SalesSummaryReport, _> = client.get("/v1/reports/sales-summary", &report_q);

    // reports:read + product.read. `days` is 1-31 and rolls back from now.
    let mut perf_q = outlet_q.clone();
    perf_q.push(("days", days.clamp(1, 31).to_string()));
    let top: Result<ProductPerformanceReport, _> =
        client.get("/v1/reports/product-performance", &perf_q);

    // stock:read
    let mut batch_q = outlet_q.clone();
    batch_q.push(("expiringWithinDays", o.expiring_days.to_string()));
    batch_q.push(("status", "active".into()));
    let batches: Result<Vec<Batch>, _> = client.get_all("/v1/batches", &batch_q);

    let mut low_q = outlet_q.clone();
    low_q.push(("belowMin", "true".into()));
    let low: Result<Vec<StockLevel>, _> = client.get_all("/v1/stock-levels", &low_q);

    Ok(Digest {
        from: o.from,
        to: o.to,
        outlet: o.outlet.clone(),
        timezone,
        revenue: section(revenue.map(|r| r.totals), "reports:read")?,
        sales: section(sales.map(|r| r.totals), "reports:read")?,
        top_sellers: section(
            top.map(|r| r.data.into_iter().take(o.top).collect()),
            "reports:read",
        )?,
        expiring_days: o.expiring_days,
        expiring_batches: section(batches, "stock:read")?,
        low_stock: section(low, "stock:read")?,
        open_shifts: section(open_shifts(client, &outlet_q), "pos:read")?,
    })
}

/// pos:read. The list holds the shifts open right now (not paged, at most
/// 200); the totals per cash movement type are only on the detail.
fn open_shifts(client: &Client, outlet_q: &[(&str, String)]) -> Result<Vec<Shift>, ApiError> {
    let open: Vec<ShiftRef> = client.get_list("/v1/pos-sessions", outlet_q)?;
    let mut shifts = Vec::new();
    for s in open {
        match client.get(&format!("/v1/pos-sessions/{}", s.id), &[]) {
            Ok(shift) => shifts.push(shift),
            // Closed between the two calls (or moved out of reach): skip it.
            Err(e) if e.code() == Some("not_found") => {}
            Err(e) => return Err(e),
        }
    }
    Ok(shifts)
}

/// Turn "access denied" into an unavailable section; every other error (bad
/// key, rate limit exhausted, server error) still aborts the digest.
fn section<T>(result: Result<T, ApiError>, scope: &str) -> Result<Section<T>, ApiError> {
    match result {
        Ok(data) => Ok(Section::Available { data }),
        Err(e) if e.is_access_denied() => {
            eprintln!("warning: section skipped: {e}");
            Ok(Section::Unavailable {
                reason: format!("no access ({e}); the key needs `{scope}`"),
            })
        }
        Err(e) => Err(e),
    }
}
