//! Service-day times. GTFS counts seconds from the start of the service day
//! and lets hours pass 23, so a bus at midnight is 24:00:00 and stays after a
//! 23:59:30 train instead of wrapping to 00:00:00.

/// Latest service-day time accepted: 48:00:00.
pub const MAX_SERVICE_SECONDS: u32 = 48 * 3600;

/// Formats seconds after the start of the service day as GTFS `HH:MM:SS`.
pub fn format_gtfs(secs: u32) -> String {
    format!(
        "{:02}:{:02}:{:02}",
        secs / 3600,
        secs % 3600 / 60,
        secs % 60
    )
}

#[cfg(test)]
mod tests {
    use super::format_gtfs;

    #[test]
    fn keeps_hours_past_midnight() {
        assert_eq!(format_gtfs(0), "00:00:00");
        assert_eq!(format_gtfs(86_370), "23:59:30");
        assert_eq!(format_gtfs(86_400), "24:00:00");
        assert_eq!(format_gtfs(86_460), "24:01:00");
        assert_eq!(format_gtfs(90_605), "25:10:05");
    }
}
