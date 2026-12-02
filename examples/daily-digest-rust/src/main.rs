use std::env;

use anyhow::{Context, Result, bail};
use chrono::{Duration, NaiveDate, Utc};
use chrono_tz::Tz;
use clap::{Parser, ValueEnum};
use daily_digest::{client::Client, digest, render, slack, window};

/// The organization's default zone. The reports echo the real one back as
/// `timezone`; this is only used to pick "today" before the first call.
const DEFAULT_TZ: Tz = chrono_tz::Asia::Jakarta;

#[derive(Clone, ValueEnum)]
enum Format {
    Text,
    Json,
}

/// Read-only owner's digest from the Medivy public API v1.
/// Needs MEDIVY_API_URL and MEDIVY_API_KEY in the environment.
#[derive(Parser)]
#[command(version)]
struct Args {
    /// Restrict to one outlet.
    #[arg(long, env = "MEDIVY_OUTLET_ID")]
    outlet: Option<String>,
    /// Last day of the digest, YYYY-MM-DD (default: today in the organization's zone).
    #[arg(long)]
    date: Option<NaiveDate>,
    /// Days covered, ending at --date (reports allow 1-92).
    #[arg(long, default_value_t = 1)]
    days: u32,
    /// IANA zone to use for the whole request instead of the organization's.
    #[arg(long, value_parser = |s: &str| s.parse::<Tz>().map_err(|e| e.to_string()))]
    timezone: Option<Tz>,
    /// Flag batches expiring within this many days.
    #[arg(long, default_value_t = 30)]
    expiring_days: u32,
    /// How many top sellers to list.
    #[arg(long, default_value_t = 5)]
    top: usize,
    /// Slack incoming webhook to post the digest to.
    #[arg(long, env = "SLACK_WEBHOOK_URL", hide_env_values = true)]
    slack_webhook: Option<String>,
    #[arg(long, value_enum, default_value = "text")]
    format: Format,
}

fn main() -> Result<()> {
    let args = Args::parse();
    let base_url = env::var("MEDIVY_API_URL").context("MEDIVY_API_URL is not set")?;
    let api_key = env::var("MEDIVY_API_KEY").context("MEDIVY_API_KEY is not set")?;

    let today = Utc::now()
        .with_timezone(&args.timezone.unwrap_or(DEFAULT_TZ))
        .date_naive();
    let to = args.date.unwrap_or(today);
    if args.days == 0 {
        bail!("--days must be at least 1");
    }
    let from = to - Duration::days(i64::from(args.days) - 1);
    window::validate(from, to, today)?;

    let client = Client::new(&base_url, &api_key)?;
    let options = digest::Options {
        outlet: args.outlet,
        from,
        to,
        timezone: args.timezone.map(|tz| tz.name().to_string()),
        expiring_days: args.expiring_days,
        top: args.top,
    };
    // On failure the error carries the requestId: quote it to Medivy support.
    let digest = digest::build(&client, &options).context("could not build the digest")?;

    let text = render::text(&digest);
    match args.format {
        Format::Text => print!("{text}"),
        Format::Json => println!("{}", serde_json::to_string_pretty(&digest)?),
    }
    if let Some(url) = args.slack_webhook {
        slack::post(&url, &slack::payload(&render::title(&digest), &text))?;
    }
    Ok(())
}
