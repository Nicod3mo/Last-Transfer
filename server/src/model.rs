//! The normalized scenario written by the Go importer (`lasttransfer-import`).

use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::time::MAX_SERVICE_SECONDS;

/// Format identifier the importer writes.
pub const SCHEMA: &str = "last-transfer.scenario.v1";
/// Longest walk between the two interchange stops: one hour.
pub const MAX_WALK_SECONDS: u32 = 3600;
/// Most transferring riders, and most passengers aboard, in one scenario.
pub const MAX_RIDERS: u32 = 1000;
/// Most stops in one trip.
pub const MAX_STOPS_PER_TRIP: usize = 500;
/// Longest name or ID, in characters.
pub const MAX_TEXT_CHARS: usize = 200;

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Scenario {
    pub schema: String,
    pub name: String,
    pub source: Source,
    pub interchange: Interchange,
    pub riders: Riders,
    pub feeder: Trip,
    pub bus: Trip,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Source {
    pub feed: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub agency: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub timezone: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub feed_version: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Interchange {
    pub name: String,
    pub from_stop_id: String,
    pub to_stop_id: String,
    pub walk_seconds: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Riders {
    pub transferring: u32,
    pub onboard: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Trip {
    pub trip_id: String,
    pub route_id: String,
    pub route_short_name: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub route_long_name: String,
    pub route_type: i32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub route_color: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub headsign: String,
    pub service_id: String,
    pub stops: Vec<StopTime>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct StopTime {
    pub stop_id: String,
    pub name: String,
    pub lat: f64,
    pub lon: f64,
    pub sequence: u32,
    /// Seconds after the start of the service day; may exceed 86400.
    pub arrival: u32,
    pub departure: u32,
    pub arrival_text: String,
    pub departure_text: String,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub interpolated: bool,
}

impl Scenario {
    /// Parses and validates a normalized scenario.
    pub fn from_json(text: &str) -> Result<Self, String> {
        let value: Value =
            serde_json::from_str(text).map_err(|e| format!("Not valid JSON: {e}"))?;
        Self::from_value(value)
    }

    /// Validates an already-parsed JSON value as a normalized scenario.
    pub fn from_value(value: Value) -> Result<Self, String> {
        if value.get("feeder").is_none() && value.get("walk_seconds").is_some() {
            return Err(
                "This is the importer's input file (walk time and riders only). \
                Run lasttransfer-import on your GTFS feed and load the normalized JSON it writes."
                    .into(),
            );
        }
        let scenario: Scenario = serde_json::from_value(value)
            .map_err(|e| format!("Not a normalized Last Transfer scenario: {e}"))?;
        scenario.validate()?;
        Ok(scenario)
    }

    /// Checks the bounds documented in the README.
    pub fn validate(&self) -> Result<(), String> {
        if self.schema != SCHEMA {
            return Err(format!(
                "Unsupported schema {:?}; expected {SCHEMA:?}.",
                self.schema
            ));
        }
        for (field, value) in [
            ("name", &self.name),
            ("source.feed", &self.source.feed),
            ("source.agency", &self.source.agency),
            ("source.timezone", &self.source.timezone),
            ("source.feed_version", &self.source.feed_version),
            ("interchange.name", &self.interchange.name),
            ("interchange.from_stop_id", &self.interchange.from_stop_id),
            ("interchange.to_stop_id", &self.interchange.to_stop_id),
        ] {
            check_text(field, value)?;
        }
        if self.interchange.walk_seconds > MAX_WALK_SECONDS {
            return Err(format!(
                "interchange.walk_seconds must be at most {MAX_WALK_SECONDS}."
            ));
        }
        if self.riders.transferring > MAX_RIDERS || self.riders.onboard > MAX_RIDERS {
            return Err(format!("Rider counts must be at most {MAX_RIDERS}."));
        }
        self.feeder.validate("feeder")?;
        self.bus.validate("bus")?;
        if self
            .feeder
            .stop_index(&self.interchange.from_stop_id)
            .is_none()
        {
            return Err(format!(
                "interchange.from_stop_id {:?} is not a stop of the feeder trip.",
                self.interchange.from_stop_id
            ));
        }
        if self.bus.stop_index(&self.interchange.to_stop_id).is_none() {
            return Err(format!(
                "interchange.to_stop_id {:?} is not a stop of the bus trip.",
                self.interchange.to_stop_id
            ));
        }
        Ok(())
    }
}

impl Trip {
    /// Position of the first visit to a stop.
    pub fn stop_index(&self, stop_id: &str) -> Option<usize> {
        self.stops.iter().position(|s| s.stop_id == stop_id)
    }

    /// The name riders know the route by.
    pub fn label(&self) -> &str {
        if self.route_short_name.is_empty() {
            &self.route_id
        } else {
            &self.route_short_name
        }
    }

    fn validate(&self, role: &str) -> Result<(), String> {
        let count = self.stops.len();
        if !(2..=MAX_STOPS_PER_TRIP).contains(&count) {
            return Err(format!(
                "{role}.stops must list 2 to {MAX_STOPS_PER_TRIP} stops; found {count}."
            ));
        }
        for (field, value) in [
            ("trip_id", &self.trip_id),
            ("route_id", &self.route_id),
            ("route_short_name", &self.route_short_name),
            ("route_long_name", &self.route_long_name),
            ("route_color", &self.route_color),
            ("headsign", &self.headsign),
            ("service_id", &self.service_id),
        ] {
            check_text(&format!("{role}.{field}"), value)?;
        }
        let mut previous = 0;
        for s in &self.stops {
            check_text(&format!("{role} stop_id"), &s.stop_id)?;
            check_text(&format!("{role} stop name"), &s.name)?;
            let valid_position = s.lat.is_finite()
                && s.lon.is_finite()
                && (-90.0..=90.0).contains(&s.lat)
                && (-180.0..=180.0).contains(&s.lon);
            if !valid_position {
                return Err(format!(
                    "{role} stop {:?} has invalid coordinates.",
                    s.stop_id
                ));
            }
            if s.arrival > MAX_SERVICE_SECONDS || s.departure > MAX_SERVICE_SECONDS {
                return Err(format!(
                    "{role} stop {:?} is later than 48:00:00.",
                    s.stop_id
                ));
            }
            if s.arrival < previous || s.departure < s.arrival {
                return Err(format!(
                    "{role} times go backwards at stop {:?}.",
                    s.stop_id
                ));
            }
            previous = s.departure;
        }
        Ok(())
    }
}

fn check_text(field: &str, value: &str) -> Result<(), String> {
    if value.chars().count() > MAX_TEXT_CHARS {
        Err(format!(
            "{field} is longer than {MAX_TEXT_CHARS} characters."
        ))
    } else {
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{BUNDLED_SCENARIO_INPUT_JSON, BUNDLED_SCENARIO_JSON};

    #[test]
    fn bundled_scenario_is_valid() {
        let s = Scenario::from_json(BUNDLED_SCENARIO_JSON).unwrap();
        assert_eq!(s.bus.label(), "N2");
    }

    #[test]
    fn raw_scenario_gets_a_helpful_error() {
        let err = Scenario::from_json(BUNDLED_SCENARIO_INPUT_JSON).unwrap_err();
        assert!(err.contains("lasttransfer-import"), "{err}");
    }

    #[test]
    fn rejects_out_of_bounds_values() {
        let mut s = Scenario::from_json(BUNDLED_SCENARIO_JSON).unwrap();
        s.riders.onboard = MAX_RIDERS + 1;
        assert!(s.validate().is_err());

        let mut s = Scenario::from_json(BUNDLED_SCENARIO_JSON).unwrap();
        s.bus.stops[3].arrival = 0;
        assert!(s.validate().unwrap_err().contains("backwards"));

        let mut s = Scenario::from_json(BUNDLED_SCENARIO_JSON).unwrap();
        s.interchange.to_stop_id = "NOPE".into();
        assert!(s.validate().is_err());
    }

    #[test]
    fn rejects_unknown_fields() {
        let mut value: Value = serde_json::from_str(BUNDLED_SCENARIO_JSON).unwrap();
        value["surprise"] = Value::Bool(true);
        assert!(Scenario::from_value(value).is_err());
    }
}
