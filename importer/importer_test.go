package importer

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func fixture(parts ...string) string {
	return filepath.Join(append([]string{"..", "fixtures"}, parts...)...)
}

func importFixture(t *testing.T) *Scenario {
	t.Helper()
	s, err := ImportFiles(fixture("port-meridian-gtfs.zip"), fixture("port-meridian.scenario.json"),
		Options{FeederTripID: "R1-2335", BusTripID: "N2-2350"})
	if err != nil {
		t.Fatalf("import fixture: %v", err)
	}
	return s
}

func stopOf(t *testing.T, trip Trip, id string) StopTime {
	t.Helper()
	i := indexOf(trip, id)
	if i < 0 {
		t.Fatalf("trip %s has no stop %s", trip.TripID, id)
	}
	return trip.Stops[i]
}

func TestFixtureSeed(t *testing.T) {
	s := importFixture(t)
	if s.Interchange.FromStopID != "INT_RAIL" || s.Interchange.ToStopID != "INT_BUS" {
		t.Fatalf("interchange = %s -> %s", s.Interchange.FromStopID, s.Interchange.ToStopID)
	}
	if arr := stopOf(t, s.Feeder, "INT_RAIL"); arr.Arrival != 86370 || arr.ArrivalText != "23:59:30" {
		t.Errorf("feeder arrival = %d %s; want 86370 23:59:30", arr.Arrival, arr.ArrivalText)
	}
	if dep := stopOf(t, s.Bus, "INT_BUS"); dep.Departure != 86400 || dep.DepartureText != "24:00:00" {
		t.Errorf("N2 departure = %d %s; want 86400 24:00:00", dep.Departure, dep.DepartureText)
	}
	if s.Interchange.WalkSeconds != 90 || s.Riders.Transferring != 8 || s.Riders.Onboard != 20 {
		t.Errorf("walk/riders = %d/%d/%d; want 90/8/20", s.Interchange.WalkSeconds, s.Riders.Transferring, s.Riders.Onboard)
	}
	if s.Bus.RouteShortName != "N2" || s.Interchange.Name != "Port Meridian Interchange" {
		t.Errorf("bus %q at %q", s.Bus.RouteShortName, s.Interchange.Name)
	}
	if last := s.Bus.Stops[len(s.Bus.Stops)-1]; last.ArrivalText != "24:15:00" || last.Arrival != 87300 {
		t.Errorf("last N2 stop = %d %s; want 87300 24:15:00", last.Arrival, last.ArrivalText)
	}
}

func TestFixtureMatchesCommittedNormalizedJSON(t *testing.T) {
	got, err := importFixture(t).JSON()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(fixture("port-meridian.normalized.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("fixtures/port-meridian.normalized.json is stale; regenerate it with\n" +
			"  go run ./cmd/lasttransfer-import -feed ../fixtures/port-meridian-gtfs.zip -scenario ../fixtures/port-meridian.scenario.json" +
			" -feeder-trip R1-2335 -bus-trip N2-2350 -o ../fixtures/port-meridian.normalized.json")
	}
}

func TestFixtureZipMatchesSources(t *testing.T) {
	zr, err := zip.OpenReader(fixture("port-meridian-gtfs.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	inZip := make(map[string]bool)
	for _, f := range zr.File {
		inZip[f.Name] = true
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if want, err := os.ReadFile(fixture("port-meridian-gtfs", f.Name)); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s in the ZIP differs from fixtures/port-meridian-gtfs; rebuild with "+
				"go run ./cmd/packfeed -dir ../fixtures/port-meridian-gtfs -o ../fixtures/port-meridian-gtfs.zip", f.Name)
		}
	}
	entries, err := os.ReadDir(fixture("port-meridian-gtfs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !inZip[e.Name()] {
			t.Errorf("%s is missing from the fixture ZIP", e.Name())
		}
	}
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, files[n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// smallFeed has a train arriving at a station's platform and a bus leaving
// from a bay of the same station, plus an unrelated bus trip.
func smallFeed() map[string]string {
	return map[string]string{
		"agency.txt": "agency_id,agency_name,agency_url,agency_timezone\nA,Test Transit,https://example.com,UTC\n",
		"routes.txt": "route_id,route_short_name,route_type\nT,T1,2\nB,B9,3\n",
		"stops.txt": "stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station\n" +
			"ST,Central,10.0000,20.0000,1,\n" +
			"P1,Central Platform,10.0000,20.0000,0,ST\n" +
			"BB,Central Bus Bay,10.0005,20.0005,0,ST\n" +
			"X1,West,10.0000,19.9800,0,\n" +
			"Y1,North,10.0200,20.0000,0,\n",
		"trips.txt": "route_id,service_id,trip_id\nT,S,TRAIN\nB,S,BUS\nB,S,OTHER\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"TRAIN,23:50:00,23:50:00,X1,1\n" +
			"TRAIN,23:59:30,23:59:30,P1,2\n" +
			"BUS,24:00:00,24:00:00,BB,1\n" +
			"BUS,24:10:00,24:10:00,Y1,2\n" +
			"OTHER,23:00:00,23:00:00,BB,1\n" +
			"OTHER,23:10:00,23:10:00,Y1,2\n",
	}
}

const smallScenario = `{"walk_seconds": 90, "transferring_riders": 8, "onboard_passengers": 20}`

func importFeed(t *testing.T, files map[string]string, scenario string, limits Limits) (*Scenario, error) {
	t.Helper()
	z := makeZip(t, files)
	return Import(bytes.NewReader(z), int64(len(z)), strings.NewReader(scenario),
		Options{FeederTripID: "TRAIN", BusTripID: "BUS", Limits: limits})
}

func wantError(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), substr) {
		t.Fatalf("error = %v; want one containing %q", err, substr)
	}
}

func TestInfersInterchangeFromParentStation(t *testing.T) {
	s, err := importFeed(t, smallFeed(), smallScenario, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Interchange.FromStopID != "P1" || s.Interchange.ToStopID != "BB" || s.Interchange.Name != "Central" {
		t.Fatalf("interchange = %+v", s.Interchange)
	}
	if s.Name != "T1 to B9 at Central" || s.Source.Agency != "Test Transit" || s.Source.Feed != "feed.zip" {
		t.Fatalf("name %q, source %+v", s.Name, s.Source)
	}
}

func TestRejectsUnknownTrip(t *testing.T) {
	z := makeZip(t, smallFeed())
	_, err := Import(bytes.NewReader(z), int64(len(z)), strings.NewReader(smallScenario),
		Options{FeederTripID: "NOPE", BusTripID: "BUS"})
	wantError(t, err, `trip_id "NOPE" is not in trips.txt`)
}

func TestReadsBOMQuotedFieldsAndAnyColumnOrder(t *testing.T) {
	files := smallFeed()
	files["stops.txt"] = "\xef\xbb\xbfstop_lon,stop_lat,stop_id,parent_station,stop_name\n" +
		"20.0000,10.0000,ST,,Central\n" +
		"20.0000,10.0000,P1,ST,\"Central, Platform 1\"\n" +
		"20.0005,10.0005,BB,ST,Central Bus Bay\n" +
		"19.9800,10.0000,X1,,West\n" +
		"20.0000,10.0200,Y1,,North\n"
	s, err := importFeed(t, files, smallScenario, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, s.Feeder, "P1").Name; got != "Central, Platform 1" {
		t.Fatalf("stop name = %q", got)
	}
}

func TestInterpolatesStopsWithoutTimes(t *testing.T) {
	files := smallFeed()
	files["stops.txt"] += "M1,Midway,10.0000,19.9900,0,\n"
	files["stop_times.txt"] = "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
		"TRAIN,23:50:00,23:50:00,X1,1\n" +
		"TRAIN,,,M1,2\n" +
		"TRAIN,23:59:30,23:59:30,P1,3\n" +
		"BUS,24:00:00,24:00:00,BB,1\n" +
		"BUS,24:10:00,24:10:00,Y1,2\n"
	s, err := importFeed(t, files, smallScenario, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	mid := stopOf(t, s.Feeder, "M1")
	if !mid.Interpolated || mid.ArrivalText != "23:54:45" {
		t.Fatalf("midway = %+v; want an interpolated 23:54:45", mid)
	}
}

func TestRejectsTimesGoingBackwards(t *testing.T) {
	files := smallFeed()
	files["stop_times.txt"] = strings.Replace(files["stop_times.txt"], "BUS,24:10:00,24:10:00", "BUS,23:10:00,23:10:00", 1)
	_, err := importFeed(t, files, smallScenario, Limits{})
	wantError(t, err, "goes back in time")
}

func TestValidatesScenarioJSON(t *testing.T) {
	cases := map[string]string{
		`{"transferring_riders": 8, "onboard_passengers": 20}`:                                           "needs walk_seconds",
		`{"walk_seconds": 90, "transferring_riders": -1, "onboard_passengers": 20}`:                      "transferring_riders must be between 0 and 1000",
		`{"walk_seconds": 4000, "transferring_riders": 8, "onboard_passengers": 20}`:                     "walk_seconds must be between 0 and 3600",
		`{"walk_seconds": 90, "transferring_riders": 8, "onboard_passengers": 20, "x": 1}`:               "unknown field",
		`{"walk_seconds": 90.5, "transferring_riders": 8, "onboard_passengers": 20}`:                     "scenario JSON",
		`{"walk_seconds": 90, "transferring_riders": 8, "onboard_passengers": 20} {}`:                    "after the object",
		`{"walk_seconds": 90, "transferring_riders": 8, "onboard_passengers": 20, "from_stop_id": "Y1"}`: "not a stop of feeder trip",
	}
	for scenario, want := range cases {
		_, err := importFeed(t, smallFeed(), scenario, Limits{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("scenario %s: error = %v; want %q", scenario, err, want)
		}
	}
}

func TestRejectsZipBomb(t *testing.T) {
	files := smallFeed()
	files["stop_times.txt"] += strings.Repeat("OTHER,23:00:00,23:00:00,BB,9\n", 100000) // ~2.9 MiB of one repeated line
	_, err := importFeed(t, files, smallScenario, Limits{})
	wantError(t, err, "likely ZIP bomb")
}

func TestEnforcesSizeLimits(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxFileBytes = 200
	_, err := importFeed(t, smallFeed(), smallScenario, limits)
	wantError(t, err, "per-file limit")

	limits = DefaultLimits()
	limits.MaxTotalBytes = 400
	_, err = importFeed(t, smallFeed(), smallScenario, limits)
	wantError(t, err, "total limit")

	limits = DefaultLimits()
	limits.MaxEntries = 3
	_, err = importFeed(t, smallFeed(), smallScenario, limits)
	wantError(t, err, "entries")

	limits = DefaultLimits()
	limits.MaxArchiveBytes = 100
	_, err = importFeed(t, smallFeed(), smallScenario, limits)
	wantError(t, err, "the feed ZIP is")

	limits = DefaultLimits()
	limits.MaxLineBytes = 40
	_, err = importFeed(t, smallFeed(), smallScenario, limits)
	wantError(t, err, "line longer than 40 bytes")
}

func TestAcceptsFeedInsideOneFolder(t *testing.T) {
	files := make(map[string]string)
	for name, body := range smallFeed() {
		files["gtfs/"+name] = body
	}
	if _, err := importFeed(t, files, smallScenario, Limits{}); err != nil {
		t.Fatal(err)
	}
}
