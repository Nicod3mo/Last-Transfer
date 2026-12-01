//! Simulation and HTTP API for Last Transfer: should the last bus hold for
//! the incoming train?

pub mod api;
pub mod command;
pub mod model;
pub mod sim;
pub mod time;

/// Normalized scenario written by the Go importer from the bundled feed.
pub const BUNDLED_SCENARIO_JSON: &str =
    include_str!("../../fixtures/port-meridian.normalized.json");

/// The bundled miniature GTFS Schedule feed, offered for download.
pub const BUNDLED_FEED_ZIP: &[u8] = include_bytes!("../../fixtures/port-meridian-gtfs.zip");

/// The scenario file the importer combined with the bundled feed.
pub const BUNDLED_SCENARIO_INPUT_JSON: &str =
    include_str!("../../fixtures/port-meridian.scenario.json");

/// Parses the bundled scenario. The tests check it, so this cannot fail at runtime.
pub fn bundled_scenario() -> model::Scenario {
    model::Scenario::from_json(BUNDLED_SCENARIO_JSON).expect("the bundled scenario is valid")
}
