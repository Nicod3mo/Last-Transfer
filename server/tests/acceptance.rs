//! The acceptance case, run against the scenario the Go importer produced
//! from the bundled GTFS feed: the R1 train arrives at 23:59:30, the group
//! walks 90 s, and N2 is published to leave at 24:00:00 with 20 aboard.

use last_transfer::{bundled_scenario, sim::simulate};

#[test]
fn bundled_fixture_matches_the_seed() {
    let s = bundled_scenario();
    let from = &s.feeder.stops[s.feeder.stop_index(&s.interchange.from_stop_id).unwrap()];
    let to = &s.bus.stops[s.bus.stop_index(&s.interchange.to_stop_id).unwrap()];
    assert_eq!(
        (from.arrival, from.arrival_text.as_str()),
        (86_370, "23:59:30")
    );
    assert_eq!(
        (to.departure, to.departure_text.as_str()),
        (86_400, "24:00:00")
    );
    assert_eq!(s.interchange.walk_seconds, 90);
    assert_eq!(s.riders.transferring, 8);
    assert_eq!(s.riders.onboard, 20);
    assert_eq!(s.bus.label(), "N2");
}

#[test]
fn a_59_second_hold_saves_nobody() {
    let r = simulate(&bundled_scenario(), 59).unwrap();
    assert_eq!(r.group.reaches_bus_stop_text, "24:01:00");
    assert_eq!(r.bus.departure_text, "24:00:59");
    assert!(!r.outcome.makes_it);
    assert_eq!(r.outcome.riders_make_it, 0);
    assert_eq!(r.outcome.riders_saved, 0);
    assert_eq!(r.outcome.margin_seconds, -1);
}

#[test]
fn a_60_second_hold_saves_all_eight_for_20_onboard_passenger_minutes() {
    let r = simulate(&bundled_scenario(), 60).unwrap();
    // The group reaches the door at the departure second and still boards.
    assert_eq!(r.group.reaches_bus_stop, 86_460);
    assert_eq!(r.bus.departure, 86_460);
    assert_eq!(r.bus.departure_text, "24:01:00");
    assert!(r.outcome.makes_it);
    assert_eq!(r.outcome.margin_seconds, 0);
    assert_eq!(r.outcome.riders_make_it, 8);
    assert_eq!(r.outcome.riders_saved, 8);
    assert_eq!(r.outcome.riders_stranded, 0);
    assert_eq!(r.outcome.added_onboard_passenger_seconds, 1200);
    assert_eq!(r.outcome.added_onboard_passenger_minutes, 20.0);
    assert_eq!(r.outcome.minimum_hold_seconds, 60);
}

#[test]
fn times_past_midnight_stay_on_the_service_day() {
    let r = simulate(&bundled_scenario(), 60).unwrap();
    assert_eq!(
        r.timetable.bus_baseline.last().unwrap().arrival_text,
        "24:15:00"
    );
    assert_eq!(
        r.timetable.bus_held.last().unwrap().arrival_text,
        "24:16:00"
    );
}
