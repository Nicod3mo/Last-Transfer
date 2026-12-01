//! The dispatcher's text command: `hold N2 60s`, `hold N2 1m30s`, `release N2`.

use crate::model::Scenario;
use crate::sim::MAX_HOLD_SECONDS;

/// Longest command accepted, in characters.
pub const MAX_COMMAND_CHARS: usize = 64;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HoldCommand {
    pub route: String,
    pub seconds: u32,
}

impl HoldCommand {
    /// Checks that the command names this scenario's bus (by route short
    /// name, route_id or trip_id, ignoring case) and returns the hold.
    pub fn resolve(&self, scenario: &Scenario) -> Result<u32, String> {
        let bus = &scenario.bus;
        let route = self.route.as_str();
        if [bus.label(), bus.route_id.as_str(), bus.trip_id.as_str()]
            .iter()
            .any(|name| name.eq_ignore_ascii_case(route))
        {
            Ok(self.seconds)
        } else {
            Err(format!(
                "Only {} can hold in this scenario, not {route:?}.",
                bus.label()
            ))
        }
    }
}

/// Parses `hold <route> <duration>` or `release <route>`.
pub fn parse(input: &str) -> Result<HoldCommand, String> {
    let text = input.trim();
    if text.is_empty() {
        return Err("Type a command such as \"hold N2 60s\".".into());
    }
    if text.chars().count() > MAX_COMMAND_CHARS {
        return Err(format!(
            "Commands are limited to {MAX_COMMAND_CHARS} characters."
        ));
    }
    let mut words = text.split_whitespace();
    let verb = words.next().unwrap_or_default().to_ascii_lowercase();
    if verb != "hold" && verb != "release" {
        return Err(format!(
            "Unknown command {verb:?}. Try \"hold N2 60s\" or \"release N2\"."
        ));
    }
    let route = words
        .next()
        .ok_or_else(|| {
            format!(
                "Say which bus to {verb}, as in \"{verb} N2{}\".",
                if verb == "hold" { " 60s" } else { "" }
            )
        })?
        .to_string();
    let rest: String = words.collect();
    if verb == "release" {
        if !rest.is_empty() {
            return Err("\"release\" takes only a route, as in \"release N2\".".into());
        }
        return Ok(HoldCommand { route, seconds: 0 });
    }
    if rest.is_empty() {
        return Err(format!("Say how long to hold, as in \"hold {route} 60s\"."));
    }
    Ok(HoldCommand {
        seconds: parse_duration(&rest)?,
        route,
    })
}

/// Reads `60`, `60s`, `90 sec`, `1m`, `1m30s` or `1m30` as seconds.
fn parse_duration(text: &str) -> Result<u32, String> {
    let bad = || {
        format!(
            "Couldn't read the duration {text:?}. Use seconds or minutes, like 60s, 90, 1m or 1m30s."
        )
    };
    let lower = text.to_ascii_lowercase();
    let bytes = lower.as_bytes();
    let mut i = 0;
    let mut total: u64 = 0;
    let mut last_unit: Option<u64> = None;
    while i < bytes.len() {
        let start = i;
        while i < bytes.len() && bytes[i].is_ascii_digit() {
            i += 1;
        }
        if start == i {
            return Err(bad());
        }
        let value: u64 = lower[start..i].parse().map_err(|_| bad())?;
        let unit_start = i;
        while i < bytes.len() && bytes[i].is_ascii_alphabetic() {
            i += 1;
        }
        let at_end = i == bytes.len();
        let unit = match &lower[unit_start..i] {
            "s" | "sec" | "secs" | "second" | "seconds" => 1,
            "m" | "min" | "mins" | "minute" | "minutes" => 60,
            // A bare number is seconds: alone ("90") or after minutes ("1m30").
            "" if at_end && matches!(last_unit, None | Some(60)) => 1,
            _ => return Err(bad()),
        };
        if last_unit.is_some_and(|previous| unit >= previous) {
            return Err(bad());
        }
        last_unit = Some(unit);
        total = value
            .checked_mul(unit)
            .and_then(|seconds| total.checked_add(seconds))
            .ok_or_else(bad)?;
    }
    if total > u64::from(MAX_HOLD_SECONDS) {
        return Err(format!(
            "A hold can be at most {MAX_HOLD_SECONDS} seconds (30 minutes)."
        ));
    }
    Ok(total as u32)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::bundled_scenario;

    fn hold(route: &str, seconds: u32) -> HoldCommand {
        HoldCommand {
            route: route.into(),
            seconds,
        }
    }

    #[test]
    fn parses_the_dispatcher_forms() {
        assert_eq!(parse("hold N2 60s"), Ok(hold("N2", 60)));
        assert_eq!(parse("  HOLD n2 60 s "), Ok(hold("n2", 60)));
        assert_eq!(parse("hold N2 90"), Ok(hold("N2", 90)));
        assert_eq!(parse("hold N2 1m"), Ok(hold("N2", 60)));
        assert_eq!(parse("hold N2 1m30s"), Ok(hold("N2", 90)));
        assert_eq!(parse("hold N2 1m30"), Ok(hold("N2", 90)));
        assert_eq!(parse("hold N2 2 minutes"), Ok(hold("N2", 120)));
        assert_eq!(parse("release N2"), Ok(hold("N2", 0)));
    }

    #[test]
    fn rejects_malformed_commands() {
        for bad in [
            "",
            "wait N2 60s",
            "hold",
            "hold N2",
            "hold N2 -5s",
            "hold N2 60x",
            "hold N2 30s1m",
            "release N2 60s",
        ] {
            assert!(parse(bad).is_err(), "{bad:?} should not parse");
        }
        assert!(parse("hold N2 1801s").unwrap_err().contains("at most 1800"));
        assert!(parse("hold N2 99999999999999999999999s").is_err());
        assert!(parse(&format!("hold N2 {}", "1".repeat(80))).is_err());
    }

    #[test]
    fn only_the_scenario_bus_can_hold() {
        let s = bundled_scenario();
        assert_eq!(parse("hold n2 60s").unwrap().resolve(&s), Ok(60));
        assert_eq!(parse("hold N2-2350 60s").unwrap().resolve(&s), Ok(60));
        let err = parse("hold R1 60s").unwrap().resolve(&s).unwrap_err();
        assert!(err.contains("Only N2"), "{err}");
    }
}
