//! The hold decision: does the transferring group reach the bus, and what
//! does the hold cost the passengers already aboard?

use serde::Serialize;

use crate::model::{Scenario, StopTime};
use crate::time::format_gtfs;

/// Longest hold the simulation accepts: 30 minutes.
pub const MAX_HOLD_SECONDS: u32 = 1800;

#[derive(Debug, Clone, Serialize)]
pub struct Simulation {
    pub scenario: Summary,
    pub hold_seconds: u32,
    pub group: Group,
    pub bus: Departure,
    pub outcome: Outcome,
    pub timetable: Timetable,
}

#[derive(Debug, Clone, Serialize)]
pub struct Summary {
    pub name: String,
    pub interchange: String,
    pub feeder_route: String,
    pub feeder_route_name: String,
    pub feeder_trip_id: String,
    pub feeder_color: String,
    pub bus_route: String,
    pub bus_route_name: String,
    pub bus_trip_id: String,
    pub bus_color: String,
}

/// The transferring riders, who walk together from the feeder to the bus.
#[derive(Debug, Clone, Serialize)]
pub struct Group {
    pub riders: u32,
    pub from_stop_id: String,
    pub from_stop_name: String,
    pub to_stop_id: String,
    pub to_stop_name: String,
    pub feeder_arrival: u32,
    pub feeder_arrival_text: String,
    pub walk_seconds: u32,
    pub reaches_bus_stop: u32,
    pub reaches_bus_stop_text: String,
}

/// The bus's departure from the interchange, published and held.
#[derive(Debug, Clone, Serialize)]
pub struct Departure {
    pub route: String,
    pub stop_id: String,
    pub scheduled_departure: u32,
    pub scheduled_departure_text: String,
    pub departure: u32,
    pub departure_text: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct Outcome {
    pub makes_it: bool,
    pub makes_it_without_hold: bool,
    pub riders_make_it: u32,
    /// Riders who connect only because of the hold.
    pub riders_saved: u32,
    pub riders_stranded: u32,
    /// Seconds from the group reaching the stop to the bus leaving; negative means missed.
    pub margin_seconds: i64,
    pub minimum_hold_seconds: u32,
    pub onboard_passengers: u32,
    pub added_onboard_passenger_seconds: u64,
    /// Passenger-minutes added for riders already aboard, rounded to 0.01.
    pub added_onboard_passenger_minutes: f64,
    pub summary: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct Timetable {
    pub feeder: Vec<Row>,
    pub bus_baseline: Vec<Row>,
    pub bus_held: Vec<Row>,
}

#[derive(Debug, Clone, Serialize)]
pub struct Row {
    pub stop_id: String,
    pub name: String,
    pub lat: f64,
    pub lon: f64,
    pub arrival: u32,
    pub arrival_text: String,
    pub departure: u32,
    pub departure_text: String,
    pub interchange: bool,
}

/// Replays the interchange with the bus held `hold_seconds` past its
/// published departure. The hold delays every later stop by the same amount.
pub fn simulate(scenario: &Scenario, hold_seconds: u32) -> Result<Simulation, String> {
    if hold_seconds > MAX_HOLD_SECONDS {
        return Err(format!(
            "A hold must be between 0 and {MAX_HOLD_SECONDS} seconds."
        ));
    }
    let ic = &scenario.interchange;
    let feeder_idx = scenario
        .feeder
        .stop_index(&ic.from_stop_id)
        .ok_or_else(|| format!("The feeder trip doesn't stop at {:?}.", ic.from_stop_id))?;
    let bus_idx = scenario
        .bus
        .stop_index(&ic.to_stop_id)
        .ok_or_else(|| format!("The bus trip doesn't stop at {:?}.", ic.to_stop_id))?;
    let from = &scenario.feeder.stops[feeder_idx];
    let to = &scenario.bus.stops[bus_idx];

    let reaches = from.arrival + ic.walk_seconds;
    let scheduled = to.departure;
    let departure = scheduled + hold_seconds;
    // Riders who reach the door at the departure second still board.
    let makes_it = reaches <= departure;
    let makes_it_without_hold = reaches <= scheduled;
    let riders = scenario.riders.transferring;
    let onboard = scenario.riders.onboard;
    let passenger_seconds = u64::from(onboard) * u64::from(hold_seconds);

    let bus_route = scenario.bus.label().to_string();
    let group = Group {
        riders,
        from_stop_id: from.stop_id.clone(),
        from_stop_name: from.name.clone(),
        to_stop_id: to.stop_id.clone(),
        to_stop_name: to.name.clone(),
        feeder_arrival: from.arrival,
        feeder_arrival_text: format_gtfs(from.arrival),
        walk_seconds: ic.walk_seconds,
        reaches_bus_stop: reaches,
        reaches_bus_stop_text: format_gtfs(reaches),
    };
    let bus = Departure {
        route: bus_route.clone(),
        stop_id: to.stop_id.clone(),
        scheduled_departure: scheduled,
        scheduled_departure_text: format_gtfs(scheduled),
        departure,
        departure_text: format_gtfs(departure),
    };
    let mut outcome = Outcome {
        makes_it,
        makes_it_without_hold,
        riders_make_it: if makes_it { riders } else { 0 },
        riders_saved: if makes_it && !makes_it_without_hold {
            riders
        } else {
            0
        },
        riders_stranded: if makes_it { 0 } else { riders },
        margin_seconds: i64::from(departure) - i64::from(reaches),
        minimum_hold_seconds: reaches.saturating_sub(scheduled),
        onboard_passengers: onboard,
        added_onboard_passenger_seconds: passenger_seconds,
        added_onboard_passenger_minutes: (passenger_seconds as f64 / 60.0 * 100.0).round() / 100.0,
        summary: String::new(),
    };
    outcome.summary = summarize(&bus_route, hold_seconds, &group, &bus, &outcome);

    let timetable = Timetable {
        feeder: scenario
            .feeder
            .stops
            .iter()
            .enumerate()
            .map(|(i, s)| row(s, s.arrival, s.departure, i == feeder_idx))
            .collect(),
        bus_baseline: scenario
            .bus
            .stops
            .iter()
            .enumerate()
            .map(|(i, s)| row(s, s.arrival, s.departure, i == bus_idx))
            .collect(),
        bus_held: scenario
            .bus
            .stops
            .iter()
            .enumerate()
            .map(|(i, s)| {
                let arrival = if i > bus_idx {
                    s.arrival + hold_seconds
                } else {
                    s.arrival
                };
                let departure = if i >= bus_idx {
                    s.departure + hold_seconds
                } else {
                    s.departure
                };
                row(s, arrival, departure, i == bus_idx)
            })
            .collect(),
    };

    Ok(Simulation {
        scenario: Summary {
            name: scenario.name.clone(),
            interchange: ic.name.clone(),
            feeder_route: scenario.feeder.label().to_string(),
            feeder_route_name: scenario.feeder.route_long_name.clone(),
            feeder_trip_id: scenario.feeder.trip_id.clone(),
            feeder_color: scenario.feeder.route_color.clone(),
            bus_route,
            bus_route_name: scenario.bus.route_long_name.clone(),
            bus_trip_id: scenario.bus.trip_id.clone(),
            bus_color: scenario.bus.route_color.clone(),
        },
        hold_seconds,
        group,
        bus,
        outcome,
        timetable,
    })
}

fn row(s: &StopTime, arrival: u32, departure: u32, interchange: bool) -> Row {
    Row {
        stop_id: s.stop_id.clone(),
        name: s.name.clone(),
        lat: s.lat,
        lon: s.lon,
        arrival,
        arrival_text: format_gtfs(arrival),
        departure,
        departure_text: format_gtfs(departure),
        interchange,
    }
}

fn summarize(bus: &str, hold: u32, group: &Group, departure: &Departure, o: &Outcome) -> String {
    let riders = plural(group.riders, "rider", "riders");
    let aboard = plural(o.onboard_passengers, "rider", "riders");
    let cost = format!(
        "{} passenger-{}",
        minutes(o.added_onboard_passenger_minutes),
        if o.added_onboard_passenger_seconds == 60 {
            "minute"
        } else {
            "minutes"
        }
    );
    let reach = &group.reaches_bus_stop_text;
    let gap = o.margin_seconds.unsigned_abs();
    if hold == 0 {
        return if o.makes_it {
            format!(
                "No hold needed: the group reaches {bus} at {reach}, {gap} s before it leaves at {}.",
                departure.scheduled_departure_text
            )
        } else {
            format!(
                "Without a hold, {bus} leaves at {} and the group reaches the stop {gap} s later, at {reach}: \
                 {riders} stranded. A {} s hold would save them.",
                departure.scheduled_departure_text, o.minimum_hold_seconds
            )
        };
    }
    match (o.makes_it, o.makes_it_without_hold) {
        (true, false) => {
            let timing = if o.margin_seconds == 0 {
                "just as it leaves".to_string()
            } else {
                format!("{gap} s before it leaves")
            };
            format!(
                "Holding {bus} {hold} s saves {riders}: they reach the bus at {reach}, {timing}. \
                 The {aboard} aboard lose {cost} in total."
            )
        }
        (true, true) => format!(
            "No hold needed: the group makes {bus} anyway. Holding {hold} s only costs the {aboard} aboard {cost}."
        ),
        (false, _) => format!(
            "Holding {bus} {hold} s saves no one: the group reaches the stop at {reach}, {gap} s after the bus \
             leaves at {}. The {aboard} aboard still lose {cost}.",
            departure.departure_text
        ),
    }
}

fn plural(n: u32, one: &str, many: &str) -> String {
    format!("{n} {}", if n == 1 { one } else { many })
}

fn minutes(value: f64) -> String {
    let text = format!("{value:.2}");
    text.trim_end_matches('0').trim_end_matches('.').to_string()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::bundled_scenario;

    #[test]
    fn boarding_at_the_departure_second_counts() {
        let r = simulate(&bundled_scenario(), 60).unwrap();
        assert_eq!(r.outcome.margin_seconds, 0);
        assert!(r.outcome.makes_it);
        assert!(
            r.outcome.summary.contains("just as it leaves"),
            "{}",
            r.outcome.summary
        );
    }

    #[test]
    fn a_hold_that_falls_short_still_costs_the_riders_aboard() {
        let r = simulate(&bundled_scenario(), 59).unwrap();
        assert_eq!(r.outcome.riders_saved, 0);
        assert_eq!(r.outcome.riders_stranded, 8);
        assert_eq!(r.outcome.added_onboard_passenger_minutes, 19.67);
        assert!(
            r.outcome.summary.contains("saves no one"),
            "{}",
            r.outcome.summary
        );
    }

    #[test]
    fn no_hold_needed_when_the_walk_is_short() {
        let mut s = bundled_scenario();
        s.interchange.walk_seconds = 20;
        let r = simulate(&s, 0).unwrap();
        assert!(r.outcome.makes_it_without_hold);
        assert_eq!(r.outcome.minimum_hold_seconds, 0);
        let held = simulate(&s, 30).unwrap();
        assert_eq!(
            held.outcome.riders_saved, 0,
            "riders who connect anyway aren't saved by a hold"
        );
        assert_eq!(held.outcome.riders_make_it, 8);
    }

    #[test]
    fn hold_shifts_only_the_interchange_departure_and_later_stops() {
        let r = simulate(&bundled_scenario(), 60).unwrap();
        let held = &r.timetable.bus_held;
        let base = &r.timetable.bus_baseline;
        let at = held.iter().position(|row| row.interchange).unwrap();
        assert_eq!(held[at].arrival, base[at].arrival);
        assert_eq!(held[at].departure, base[at].departure + 60);
        assert_eq!(held[at - 1].departure, base[at - 1].departure);
        assert_eq!(held[at + 1].arrival, base[at + 1].arrival + 60);
    }

    #[test]
    fn rejects_holds_over_the_limit() {
        assert!(simulate(&bundled_scenario(), MAX_HOLD_SECONDS).is_ok());
        assert!(simulate(&bundled_scenario(), MAX_HOLD_SECONDS + 1).is_err());
    }

    #[test]
    fn formats_minutes_without_trailing_zeros() {
        assert_eq!(minutes(20.0), "20");
        assert_eq!(minutes(19.67), "19.67");
        assert_eq!(minutes(0.5), "0.5");
    }
}
