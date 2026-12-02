//! No network: a local wiremock server plays the Medivy API with realistic
//! camelCase bodies and the v1 error shape.

use daily_digest::{
    client::Client,
    digest::{self, Digest, Options, Section},
    render, slack,
};
use serde_json::{Value, json};
use wiremock::{
    Mock, MockServer, ResponseTemplate,
    matchers::{method, path, query_param, query_param_is_missing},
};

/// A wiremock server that keeps its runtime alive, so the blocking client can
/// be used from a plain `#[test]`.
struct Api {
    rt: tokio::runtime::Runtime,
    server: MockServer,
}

impl Api {
    fn new() -> Self {
        let rt = tokio::runtime::Runtime::new().unwrap();
        let server = rt.block_on(MockServer::start());
        Self { rt, server }
    }

    fn mount(&self, mock: Mock) {
        self.rt.block_on(mock.mount(&self.server));
    }

    fn get(&self, p: &str, response: ResponseTemplate) {
        self.mount(
            Mock::given(method("GET"))
                .and(path(p))
                .respond_with(response),
        );
    }

    fn ok(&self, p: &str, body: Value) {
        self.get(p, ResponseTemplate::new(200).set_body_json(body));
    }

    fn client(&self) -> Client {
        Client::new(&self.server.uri(), "mdv_test_key").unwrap()
    }

    fn requests(&self, p: &str) -> Vec<String> {
        let all = self.rt.block_on(self.server.received_requests()).unwrap();
        all.iter()
            .filter(|r| r.url.path() == p)
            .map(|r| r.url.query().unwrap_or("").to_string())
            .collect()
    }

    /// Every endpoint the digest calls, with a key that has no `cost:read`.
    /// wiremock answers with the FIRST mock that matches, so a test that wants
    /// a different answer mounts its own mock before this one, or skips the
    /// path here.
    fn mount_all(&self, skip: &[&str]) {
        let routes = [
            ("/v1/reports/revenue", revenue(false)),
            ("/v1/reports/sales-summary", sales_summary()),
            ("/v1/reports/product-performance", product_performance()),
            (
                "/v1/batches",
                json!({ "data": [batch("B-1", "2026-12-20")], "nextCursor": null }),
            ),
            ("/v1/stock-levels", stock_levels()),
            (
                "/v1/pos-sessions",
                json!({ "data": [{ "id": "ps_1" }], "nextCursor": null }),
            ),
            ("/v1/pos-sessions/ps_1", shift()),
        ];
        for (p, body) in routes {
            if !skip.contains(&p) {
                self.ok(p, body);
            }
        }
    }
}

fn error(status: u16, code: &str, message: &str) -> ResponseTemplate {
    ResponseTemplate::new(status)
        .insert_header("x-request-id", "req_header")
        .set_body_json(
            json!({ "error": { "code": code, "message": message, "requestId": "req_abc123" } }),
        )
}

fn revenue(with_cost: bool) -> Value {
    let mut totals = json!({
        "orders": 42, "grossSales": 5400000, "discount": 150000, "tax": 0, "refunds": 50000,
        "refundCount": 1, "sales": 5200000, "fees": 0, "revenue": 5250000,
        "invoiceRevenueActual": 0, "invoiceRevenueExpected": 0
    });
    if with_cost {
        totals["cogs"] = json!(3600000);
        totals["grossProfit"] = json!(1650000);
        totals["grossMarginPct"] = json!(31.4);
    }
    json!({ "data": { "from": "2026-12-01", "to": "2026-12-01", "groupBy": "day",
        "timezone": "Asia/Makassar", "totals": totals, "series": [] } })
}

fn sales_summary() -> Value {
    json!({ "data": { "from": "2026-12-01", "to": "2026-12-01", "timezone": "Asia/Makassar",
        "totals": { "count": 42, "total": 5200000, "avgBasket": 123809.52, "refundCount": 1,
                    "refundAmount": 50000, "refundRatePct": 2.4, "voidCount": 0 },
        "bySellingType": [], "daily": [] } })
}

fn product_performance() -> Value {
    json!({ "data": { "days": 1, "boughtTogether": [], "data": [
        { "variantId": "v1", "productName": "Paracetamol 500 mg", "variantName": "Strip of 10",
          "qtySold": 80, "revenue": 400000, "transactionCount": 30, "velocity": "fast" },
        { "variantId": "v2", "productName": "Vitamin C", "variantName": "Bottle",
          "qtySold": 25, "revenue": 625000, "transactionCount": 20, "velocity": "medium" },
        { "variantId": "v3", "productName": "Masker", "variantName": "Box",
          "qtySold": 5, "revenue": 100000, "transactionCount": 5, "velocity": "slow" }
    ] } })
}

fn batch(no: &str, expiry: &str) -> Value {
    json!({ "id": format!("b_{no}"), "batchNo": no, "expiryDate": expiry, "status": "active",
        "remainingQty": 12, "productName": "Amoxicillin", "variantName": "Box of 100",
        "outletId": "o1", "timezone": "Asia/Makassar", "outletName": "Makassar 1" })
}

fn stock_levels() -> Value {
    json!({ "data": [{ "id": "sl_1", "outletId": "o1", "timezone": "Asia/Makassar",
        "outletName": "Makassar 1", "productName": "Insulin", "variantName": "Pen",
        "qtyOnHand": 2, "minStock": 10 }], "nextCursor": null })
}

fn shift() -> Value {
    json!({ "data": { "id": "ps_1", "sessionNumber": "SH-0001", "status": "open",
        "registerName": "Kasir 1", "outletName": "Makassar 1", "cashierName": "Sari",
        "openedAt": "2026-12-01T08:00:00.000+08:00", "totalSales": 1800000, "transactionCount": 15,
        "openingFloat": 500000, "cashMovements": [
            { "type": "cash-in", "count": 1, "amount": 200000 },
            { "type": "bank-drop", "count": 2, "amount": 1000000 } ] } })
}

fn options() -> Options {
    Options {
        outlet: None,
        from: "2026-12-01".parse().unwrap(),
        to: "2026-12-01".parse().unwrap(),
        timezone: None,
        expiring_days: 30,
        top: 2,
    }
}

fn build(api: &Api) -> Digest {
    digest::build(&api.client(), &options()).unwrap()
}

#[test]
fn builds_the_digest_from_fixtures() {
    let api = Api::new();
    api.mount_all(&[]);
    let d = build(&api);

    // The report's own timezone is used, not a guess.
    assert_eq!(d.timezone.as_deref(), Some("Asia/Makassar"));
    let Section::Available { data: top } = &d.top_sellers else {
        panic!("top sellers")
    };
    assert_eq!(top.len(), 2); // --top 2 of 3 rows
    let Section::Available { data: shifts } = &d.open_shifts else {
        panic!("shifts")
    };
    assert_eq!(shifts[0].cash_movements.len(), 2);
    // The offset of the outlet survives parsing.
    assert_eq!(
        shifts[0].opened_at.unwrap().to_rfc3339(),
        "2026-12-01T08:00:00+08:00"
    );

    let text = render::text(&d);
    assert!(text.contains("revenue Rp 5.250.000"));
    assert!(text.contains("1. Paracetamol 500 mg / Strip of 10: 80 sold"));
    assert!(text.contains("2026-12-20 Amoxicillin / Box of 100 batch B-1"));
    assert!(text.contains("Insulin / Pen: 2 on hand, minimum 10"));
    assert!(text.contains("SH-0001 Kasir 1"));
    assert!(text.contains("bank-drop x2: Rp 1.000.000"));

    // Sent with the documented params and the bearer key.
    let q = api.requests("/v1/reports/revenue").remove(0);
    assert!(q.contains("from=2026-12-01") && q.contains("to=2026-12-01"));
    assert!(api.requests("/v1/stock-levels")[0].contains("belowMin=true"));
    assert!(api.requests("/v1/batches")[0].contains("expiringWithinDays=30"));
    assert!(api.requests("/v1/reports/product-performance")[0].contains("days=1"));
}

#[test]
fn follows_cursors_across_two_pages() {
    let api = Api::new();
    api.mount_all(&["/v1/batches"]);
    api.mount(
        Mock::given(method("GET"))
            .and(path("/v1/batches"))
            .and(query_param_is_missing("cursor"))
            .and(query_param("limit", "100"))
            .respond_with(ResponseTemplate::new(200).set_body_json(
                json!({ "data": [batch("B-1", "2026-12-20")], "nextCursor": "cur_2" }),
            )),
    );
    api.mount(
        Mock::given(method("GET"))
            .and(path("/v1/batches"))
            .and(query_param("cursor", "cur_2"))
            .and(query_param("limit", "100"))
            .and(query_param("expiringWithinDays", "30")) // filters repeat on every page
            .respond_with(ResponseTemplate::new(200).set_body_json(
                json!({ "data": [batch("B-2", "2026-12-05")], "nextCursor": null }),
            )),
    );
    let d = build(&api);

    let Section::Available { data: batches } = &d.expiring_batches else {
        panic!("batches")
    };
    assert_eq!(batches.len(), 2);
    assert_eq!(api.requests("/v1/batches").len(), 2);
    // Soonest expiry first in the text.
    let text = render::text(&d);
    assert!(text.find("batch B-2").unwrap() < text.find("batch B-1").unwrap());
}

#[test]
fn missing_scope_skips_only_that_section() {
    let api = Api::new();

    api.get(
        "/v1/stock-levels",
        error(
            403,
            "insufficient_scope",
            "This endpoint needs the `stock:read` scope on the API key",
        ),
    );
    api.mount_all(&["/v1/stock-levels"]);
    let d = build(&api);

    let Section::Unavailable { reason } = &d.low_stock else {
        panic!("should be unavailable")
    };
    assert!(reason.contains("insufficient_scope") && reason.contains("req_abc123"));
    assert!(matches!(d.revenue, Section::Available { .. }));
    assert!(matches!(d.expiring_batches, Section::Available { .. }));
    assert!(render::text(&d).contains("unavailable: no access"));
}

#[test]
fn other_errors_still_abort() {
    let api = Api::new();

    api.get(
        "/v1/reports/revenue",
        error(401, "invalid_api_key", "The API key is not valid"),
    );
    api.mount_all(&["/v1/reports/revenue"]);
    let err = digest::build(&api.client(), &options()).unwrap_err();
    assert_eq!(err.code(), Some("invalid_api_key"));
    assert!(err.to_string().contains("req_abc123"));
}

#[test]
fn retries_after_429_with_retry_after() {
    let api = Api::new();
    api.mount(
        Mock::given(method("GET"))
            .and(path("/v1/reports/revenue"))
            .respond_with(
                error(429, "rate_limited", "Too many report requests")
                    .insert_header("Retry-After", "0")
                    .insert_header("RateLimit-Remaining", "0"),
            )
            .up_to_n_times(1),
    );
    api.mount_all(&[]);
    let d = build(&api);

    assert!(matches!(d.revenue, Section::Available { .. }));
    assert_eq!(api.requests("/v1/reports/revenue").len(), 2); // 429, then success
}

#[test]
fn cost_fields_absent_are_not_zero() {
    let api = Api::new();
    api.mount_all(&[]);
    let d = build(&api);

    let Section::Available { data: totals } = &d.revenue else {
        panic!("revenue")
    };
    assert_eq!(totals.gross_profit, None);
    assert!(!render::text(&d).contains("gross profit"));
    let json = serde_json::to_value(&d).unwrap();
    assert!(json["revenue"]["data"].get("cogs").is_none());
    assert!(json["topSellers"]["data"][0].get("margin").is_none());
}

#[test]
fn cost_fields_present_show_a_margin_line() {
    let api = Api::new();
    api.ok("/v1/reports/revenue", revenue(true));
    api.mount_all(&["/v1/reports/revenue"]);
    let d = build(&api);

    assert!(render::text(&d).contains("gross profit Rp 1.650.000 (31.4%)"));
}

#[test]
fn posts_the_slack_payload() {
    let api = Api::new();
    api.mount_all(&[]);
    api.mount(
        Mock::given(method("POST"))
            .and(path("/hook"))
            .respond_with(ResponseTemplate::new(200).set_body_string("ok")),
    );
    let d = build(&api);
    let payload = slack::payload(&render::title(&d), &render::text(&d));
    slack::post(&format!("{}/hook", api.server.uri()), &payload).unwrap();

    let received = api.rt.block_on(api.server.received_requests()).unwrap();
    let body: Value = received
        .iter()
        .find(|r| r.method.as_str() == "POST")
        .unwrap()
        .body_json()
        .unwrap();
    assert_eq!(
        body["blocks"][0]["text"]["text"],
        "Daily digest, 2026-12-01"
    );
    assert!(
        body["blocks"][1]["text"]["text"]
            .as_str()
            .unwrap()
            .starts_with("```")
    );
}
