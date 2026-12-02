//! Serde structs for only the fields the digest uses; unknown fields are
//! ignored. Keys are camelCase, money is a JSON number in IDR, quantities are
//! base units. Nullable numbers are `Option`.
//!
//! Cost fields (`cogs`, `grossProfit`, `grossMarginPct`, `unitCost`, ...) are
//! ABSENT, not null and not 0, unless the key has `cost:read` and its user has
//! `cost.read`. They are `Option` here and skipped on output when `None`, so
//! "no cost access" never looks like "zero cost".

use chrono::{DateTime, FixedOffset};
use serde::{Deserialize, Serialize};

/// `{ "data": ... }` for single records and report objects.
#[derive(Debug, Deserialize)]
pub struct Envelope<T> {
    pub data: T,
}

/// `{ "data": [...], "nextCursor": "..." | null }` for lists.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Page<T> {
    pub data: Vec<T>,
    pub next_cursor: Option<String>,
}

#[derive(Debug, Deserialize)]
pub struct ErrorEnvelope {
    pub error: ErrorBody,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ErrorBody {
    pub code: String,
    pub message: String,
    pub request_id: Option<String>,
}

/// `GET /v1/reports/revenue`. `timezone` is the zone the day buckets use.
#[derive(Debug, Deserialize)]
pub struct RevenueReport {
    pub timezone: Option<String>,
    pub totals: RevenueTotals,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RevenueTotals {
    pub orders: Option<f64>,
    pub gross_sales: Option<f64>,
    pub discount: Option<f64>,
    pub refunds: Option<f64>,
    pub revenue: Option<f64>,
    // Cost fields: only present with `cost:read`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub cogs: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub gross_profit: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub gross_margin_pct: Option<f64>,
}

/// `GET /v1/reports/sales-summary`.
#[derive(Debug, Deserialize)]
pub struct SalesSummaryReport {
    pub totals: SalesTotals,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct SalesTotals {
    pub count: Option<f64>,
    pub total: Option<f64>,
    pub avg_basket: Option<f64>,
    pub refund_count: Option<f64>,
    pub void_count: Option<f64>,
}

/// `GET /v1/reports/product-performance`: `data` is one row per variant sold,
/// most sold first.
#[derive(Debug, Deserialize)]
pub struct ProductPerformanceReport {
    pub data: Vec<TopSeller>,
}

#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct TopSeller {
    pub product_name: Option<String>,
    pub variant_name: Option<String>,
    pub qty_sold: Option<f64>,
    pub revenue: Option<f64>,
    /// Cost field: only present with `cost:read`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub margin: Option<f64>,
}

/// `GET /v1/batches`. `expiryDate` is a date-only `YYYY-MM-DD` (no zone).
#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Batch {
    pub batch_no: Option<String>,
    pub expiry_date: Option<String>,
    pub remaining_qty: Option<f64>,
    pub product_name: Option<String>,
    pub variant_name: Option<String>,
    pub outlet_name: Option<String>,
}

/// `GET /v1/stock-levels` (quantities in base units).
#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct StockLevel {
    pub product_name: Option<String>,
    pub variant_name: Option<String>,
    pub outlet_name: Option<String>,
    pub qty_on_hand: Option<f64>,
    pub min_stock: Option<f64>,
}

/// `GET /v1/pos-sessions` rows (shifts open right now); only the id is needed
/// to fetch the detail.
#[derive(Debug, Deserialize)]
pub struct ShiftRef {
    pub id: String,
}

/// `GET /v1/pos-sessions/{id}`. Timestamps keep the offset of the shift's
/// outlet, so parse them as instants (never cut the string to get a day).
#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Shift {
    pub session_number: Option<String>,
    pub register_name: Option<String>,
    pub outlet_name: Option<String>,
    pub cashier_name: Option<String>,
    pub opened_at: Option<DateTime<FixedOffset>>,
    pub total_sales: Option<f64>,
    pub transaction_count: Option<f64>,
    pub opening_float: Option<f64>,
    /// Manual cash movements totalled per type (`cash-in`, `cash-out`, ...).
    #[serde(default)]
    pub cash_movements: Vec<CashMovementTotal>,
}

#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
pub struct CashMovementTotal {
    #[serde(rename = "type")]
    pub kind: Option<String>,
    pub count: Option<f64>,
    pub amount: Option<f64>,
}
