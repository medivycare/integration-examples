//! Report window rules. The server enforces them too (400 `invalid_request`);
//! checking first gives a clear message and saves a call against the report
//! rate limit (10 per 60 s per key).

use chrono::NaiveDate;

/// A report window may cover at most this many days, both ends inclusive.
pub const MAX_WINDOW_DAYS: i64 = 92;

#[derive(Debug, PartialEq, Eq, thiserror::Error)]
pub enum WindowError {
    #[error("`from` ({from}) is after `to` ({to})")]
    Inverted { from: NaiveDate, to: NaiveDate },
    #[error("window of {days} days is too long; reports allow at most {MAX_WINDOW_DAYS}")]
    TooLong { days: i64 },
    #[error("`to` ({to}) is after today ({today}) in the organization's timezone")]
    InFuture { to: NaiveDate, today: NaiveDate },
}

/// `from` and `to` are whole local days. `today` must be today in the
/// organization's timezone (the report response echoes it as `timezone`).
pub fn validate(from: NaiveDate, to: NaiveDate, today: NaiveDate) -> Result<(), WindowError> {
    if from > to {
        return Err(WindowError::Inverted { from, to });
    }
    let days = (to - from).num_days() + 1;
    if days > MAX_WINDOW_DAYS {
        return Err(WindowError::TooLong { days });
    }
    if to > today {
        return Err(WindowError::InFuture { to, today });
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn d(s: &str) -> NaiveDate {
        s.parse().unwrap()
    }

    #[test]
    fn accepts_a_single_day_and_exactly_92_days() {
        let today = d("2026-12-01");
        assert!(validate(today, today, today).is_ok());
        assert!(validate(d("2026-09-01"), today, today).is_ok()); // 92 days inclusive
    }

    #[test]
    fn rejects_93_days() {
        let today = d("2026-12-01");
        assert_eq!(
            validate(d("2026-08-31"), today, today),
            Err(WindowError::TooLong { days: 93 })
        );
    }

    #[test]
    fn rejects_a_window_ending_after_today() {
        let today = d("2026-12-01");
        assert_eq!(
            validate(today, d("2026-12-02"), today),
            Err(WindowError::InFuture {
                to: d("2026-12-02"),
                today
            })
        );
    }

    #[test]
    fn rejects_inverted_window() {
        let today = d("2026-12-01");
        assert!(matches!(
            validate(today, d("2026-11-30"), today),
            Err(WindowError::Inverted { .. })
        ));
    }
}
