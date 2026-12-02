//! Plain-text rendering of a digest (also the body of the Slack message).

use std::fmt::Write;

use crate::digest::{Digest, Section};

/// Money is a JSON number in IDR; print it the Indonesian way, `Rp 1.250.000`.
pub fn idr(v: f64) -> String {
    let n = v.round() as i64;
    let digits = n.unsigned_abs().to_string();
    let mut out = String::new();
    for (i, ch) in digits.chars().enumerate() {
        if i > 0 && (digits.len() - i).is_multiple_of(3) {
            out.push('.');
        }
        out.push(ch);
    }
    format!("{}Rp {out}", if n < 0 { "-" } else { "" })
}

fn money(v: Option<f64>) -> String {
    v.map_or("-".into(), idr)
}

/// Quantities are base units, shown as stored.
fn qty(v: Option<f64>) -> String {
    v.map_or("-".into(), |v| format!("{v}"))
}

fn name(product: &Option<String>, variant: &Option<String>) -> String {
    match (product, variant) {
        (Some(p), Some(v)) if p != v => format!("{p} / {v}"),
        (Some(p), _) => p.clone(),
        (None, Some(v)) => v.clone(),
        _ => "(unnamed)".into(),
    }
}

pub fn title(d: &Digest) -> String {
    let range = if d.from == d.to {
        d.from.to_string()
    } else {
        format!("{} to {}", d.from, d.to)
    };
    format!("Daily digest, {range}")
}

pub fn text(d: &Digest) -> String {
    let mut o = String::new();
    let tz = d.timezone.as_deref().unwrap_or("organization timezone");
    let outlet = d.outlet.as_deref().unwrap_or("all outlets");
    let _ = writeln!(o, "{} ({tz}; {outlet})\n", title(d));

    heading(&mut o, "Revenue");
    body(&mut o, &d.revenue, |o, r| {
        let _ = writeln!(
            o,
            "  revenue {}, gross sales {}, discounts {}, refunds {}",
            money(r.revenue),
            money(r.gross_sales),
            money(r.discount),
            money(r.refunds)
        );
        // Absent without `cost:read`: say nothing rather than print zero.
        if let Some(profit) = r.gross_profit {
            let pct = r
                .gross_margin_pct
                .map_or(String::new(), |p| format!(" ({p:.1}%)"));
            let _ = writeln!(o, "  gross profit {}{pct}", idr(profit));
        }
    });

    heading(&mut o, "Sales");
    body(&mut o, &d.sales, |o, s| {
        let _ = writeln!(
            o,
            "  {} sales totalling {}, average basket {}, {} refunds, {} voids",
            qty(s.count),
            money(s.total),
            money(s.avg_basket),
            qty(s.refund_count),
            qty(s.void_count)
        );
    });

    heading(&mut o, "Top sellers (rolling window ending now)");
    body(&mut o, &d.top_sellers, |o, rows| {
        if rows.is_empty() {
            let _ = writeln!(o, "  no sales");
        }
        for (i, r) in rows.iter().enumerate() {
            let _ = writeln!(
                o,
                "  {}. {}: {} sold, {}",
                i + 1,
                name(&r.product_name, &r.variant_name),
                qty(r.qty_sold),
                money(r.revenue)
            );
        }
    });

    heading(
        &mut o,
        &format!("Batches expiring within {} days", d.expiring_days),
    );
    body(&mut o, &d.expiring_batches, |o, rows| {
        if rows.is_empty() {
            let _ = writeln!(o, "  none");
        }
        let mut rows: Vec<_> = rows.iter().collect();
        rows.sort_by(|a, b| a.expiry_date.cmp(&b.expiry_date)); // YYYY-MM-DD sorts as text
        for b in rows.iter().take(10) {
            let _ = writeln!(
                o,
                "  {} {} batch {}: {} left ({})",
                b.expiry_date.as_deref().unwrap_or("?"),
                name(&b.product_name, &b.variant_name),
                b.batch_no.as_deref().unwrap_or("-"),
                qty(b.remaining_qty),
                b.outlet_name.as_deref().unwrap_or("-")
            );
        }
        if rows.len() > 10 {
            let _ = writeln!(o, "  ... and {} more", rows.len() - 10);
        }
    });

    heading(&mut o, "Below minimum stock");
    body(&mut o, &d.low_stock, |o, rows| {
        if rows.is_empty() {
            let _ = writeln!(o, "  none");
        }
        for s in rows.iter().take(10) {
            let _ = writeln!(
                o,
                "  {}: {} on hand, minimum {} ({})",
                name(&s.product_name, &s.variant_name),
                qty(s.qty_on_hand),
                qty(s.min_stock),
                s.outlet_name.as_deref().unwrap_or("-")
            );
        }
        if rows.len() > 10 {
            let _ = writeln!(o, "  ... and {} more", rows.len() - 10);
        }
    });

    heading(&mut o, "Open shifts");
    body(&mut o, &d.open_shifts, |o, rows| {
        if rows.is_empty() {
            let _ = writeln!(o, "  no open shifts");
        }
        for s in rows {
            // The timestamp keeps the outlet's own offset; print it as is.
            let opened = s
                .opened_at
                .map_or("?".into(), |t| t.format("%Y-%m-%d %H:%M %:z").to_string());
            let _ = writeln!(
                o,
                "  {} {} at {}, {} since {opened}: {} sales, {} takings, float {}",
                s.session_number.as_deref().unwrap_or("-"),
                s.register_name.as_deref().unwrap_or("-"),
                s.outlet_name.as_deref().unwrap_or("-"),
                s.cashier_name.as_deref().unwrap_or("-"),
                qty(s.transaction_count),
                money(s.total_sales),
                money(s.opening_float)
            );
            for m in &s.cash_movements {
                let _ = writeln!(
                    o,
                    "      {} x{}: {}",
                    m.kind.as_deref().unwrap_or("?"),
                    qty(m.count),
                    money(m.amount)
                );
            }
        }
    });
    o
}

fn heading(o: &mut String, h: &str) {
    let _ = writeln!(o, "{h}");
}

fn body<T>(o: &mut String, s: &Section<T>, f: impl FnOnce(&mut String, &T)) {
    match s {
        Section::Available { data } => f(o, data),
        Section::Unavailable { reason } => {
            let _ = writeln!(o, "  unavailable: {reason}");
        }
    }
    o.push('\n');
}

#[cfg(test)]
mod tests {
    use super::idr;

    #[test]
    fn formats_rupiah() {
        assert_eq!(idr(0.0), "Rp 0");
        assert_eq!(idr(1250000.0), "Rp 1.250.000");
        assert_eq!(idr(-9500.4), "-Rp 9.500");
    }
}
