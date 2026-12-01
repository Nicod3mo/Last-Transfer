// Package importer turns two explicitly selected trips from a GTFS Schedule
// ZIP, plus a small scenario file, into the normalized scenario JSON that the
// Last Transfer server replays.
package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Schema identifies the normalized scenario format.
const Schema = "last-transfer.scenario.v1"

// Bounds on scenario values, shared with the server.
const (
	MaxWalkSeconds  = 3600
	MaxRiders       = 1000
	MaxStopsPerTrip = 500
	MaxTextRunes    = 200
	maxInferMeters  = 1000.0
)

// Scenario is the normalized output: everything the simulation needs.
// Times are seconds after the start of the GTFS service day and may exceed
// 86400 for trips that run past midnight.
type Scenario struct {
	Schema      string      `json:"schema"`
	Name        string      `json:"name"`
	Source      Source      `json:"source"`
	Interchange Interchange `json:"interchange"`
	Riders      Riders      `json:"riders"`
	Feeder      Trip        `json:"feeder"`
	Bus         Trip        `json:"bus"`
}

// Source describes the feed the trips came from.
type Source struct {
	Feed        string `json:"feed"`
	Agency      string `json:"agency,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	FeedVersion string `json:"feed_version,omitempty"`
}

// Interchange is where riders leave the feeder and walk to the bus.
type Interchange struct {
	Name        string `json:"name"`
	FromStopID  string `json:"from_stop_id"`
	ToStopID    string `json:"to_stop_id"`
	WalkSeconds int    `json:"walk_seconds"`
}

// Riders counts the transferring group and the passengers already on the bus.
type Riders struct {
	Transferring int `json:"transferring"`
	Onboard      int `json:"onboard"`
}

// Trip is one selected trip with its stops in order.
type Trip struct {
	TripID         string     `json:"trip_id"`
	RouteID        string     `json:"route_id"`
	RouteShortName string     `json:"route_short_name"`
	RouteLongName  string     `json:"route_long_name,omitempty"`
	RouteType      int        `json:"route_type"`
	RouteColor     string     `json:"route_color,omitempty"`
	Headsign       string     `json:"headsign,omitempty"`
	ServiceID      string     `json:"service_id"`
	Stops          []StopTime `json:"stops"`
}

// StopTime is one stop of a trip, joined with its stops.txt row.
type StopTime struct {
	StopID        string  `json:"stop_id"`
	Name          string  `json:"name"`
	Lat           float64 `json:"lat"`
	Lon           float64 `json:"lon"`
	Sequence      int     `json:"sequence"`
	Arrival       int     `json:"arrival"`
	Departure     int     `json:"departure"`
	ArrivalText   string  `json:"arrival_text"`
	DepartureText string  `json:"departure_text"`
	Interpolated  bool    `json:"interpolated,omitempty"`
}

// Options selects the two trips and the limits to enforce.
type Options struct {
	FeederTripID string // trip_id of the incoming train
	BusTripID    string // trip_id of the bus that may hold
	FeedName     string // label for the feed in the output; defaults to "feed.zip"
	Limits       Limits // zero value means DefaultLimits()
}

// JSON renders the scenario as indented JSON with a trailing newline.
func (s *Scenario) JSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ImportFiles reads a feed ZIP and a scenario JSON from disk.
func ImportFiles(feedPath, scenarioPath string, opts Options) (*Scenario, error) {
	feed, err := os.Open(feedPath)
	if err != nil {
		return nil, err
	}
	defer feed.Close()
	info, err := feed.Stat()
	if err != nil {
		return nil, err
	}
	scenario, err := os.Open(scenarioPath)
	if err != nil {
		return nil, err
	}
	defer scenario.Close()
	if opts.FeedName == "" {
		opts.FeedName = filepath.Base(feedPath)
	}
	return Import(feed, info.Size(), scenario, opts)
}

// Import reads the two selected trips from a GTFS Schedule ZIP (stops.txt,
// trips.txt, stop_times.txt and routes.txt; agency.txt and feed_info.txt when
// present) and combines them with the scenario JSON.
func Import(feed io.ReaderAt, size int64, scenario io.Reader, opts Options) (*Scenario, error) {
	if opts.Limits == (Limits{}) {
		opts.Limits = DefaultLimits()
	}
	if err := opts.Limits.validate(); err != nil {
		return nil, err
	}
	if opts.FeederTripID == "" || opts.BusTripID == "" {
		return nil, errors.New("select both trips: the feeder trip_id and the bus trip_id")
	}
	if opts.FeederTripID == opts.BusTripID {
		return nil, errors.New("the feeder and bus trip IDs must differ")
	}
	if opts.FeedName == "" {
		opts.FeedName = "feed.zip"
	}

	in, err := readScenarioInput(scenario, opts.Limits.MaxScenarioBytes)
	if err != nil {
		return nil, err
	}
	a, err := openArchive(feed, size, opts.Limits)
	if err != nil {
		return nil, err
	}
	trips, err := readTrips(a, opts.FeederTripID, opts.BusTripID)
	if err != nil {
		return nil, err
	}
	routes, err := readRoutes(a, trips)
	if err != nil {
		return nil, err
	}
	if err := readStopTimes(a, trips); err != nil {
		return nil, err
	}
	stops, err := readStops(a)
	if err != nil {
		return nil, err
	}
	source, err := readSource(a, opts.FeedName)
	if err != nil {
		return nil, err
	}
	feeder, err := buildTrip(trips[opts.FeederTripID], routes, stops)
	if err != nil {
		return nil, err
	}
	bus, err := buildTrip(trips[opts.BusTripID], routes, stops)
	if err != nil {
		return nil, err
	}
	from, to, err := resolveInterchange(in, feeder, bus, stops)
	if err != nil {
		return nil, err
	}
	where := interchangeName(from, feeder, stops)
	name := in.Name
	if name == "" {
		name = fmt.Sprintf("%s to %s at %s", feeder.RouteShortName, bus.RouteShortName, where)
	}
	return &Scenario{
		Schema:      Schema,
		Name:        clip(name),
		Source:      source,
		Interchange: Interchange{Name: where, FromStopID: from, ToStopID: to, WalkSeconds: *in.WalkSeconds},
		Riders:      Riders{Transferring: *in.TransferringRiders, Onboard: *in.OnboardPassengers},
		Feeder:      feeder,
		Bus:         bus,
	}, nil
}

type scenarioInput struct {
	Name               string `json:"name"`
	FromStopID         string `json:"from_stop_id"`
	ToStopID           string `json:"to_stop_id"`
	WalkSeconds        *int   `json:"walk_seconds"`
	TransferringRiders *int   `json:"transferring_riders"`
	OnboardPassengers  *int   `json:"onboard_passengers"`
}

func readScenarioInput(r io.Reader, limit int64) (scenarioInput, error) {
	var in scenarioInput
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return in, fmt.Errorf("read scenario JSON: %w", err)
	}
	if int64(len(data)) > limit {
		return in, fmt.Errorf("the scenario JSON is larger than %d bytes", limit)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, fmt.Errorf("scenario JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return in, errors.New("scenario JSON: unexpected data after the object")
	}
	for _, c := range []struct {
		field string
		value *int
		max   int
	}{
		{"walk_seconds", in.WalkSeconds, MaxWalkSeconds},
		{"transferring_riders", in.TransferringRiders, MaxRiders},
		{"onboard_passengers", in.OnboardPassengers, MaxRiders},
	} {
		if c.value == nil {
			return in, fmt.Errorf("scenario JSON needs %s", c.field)
		}
		if *c.value < 0 || *c.value > c.max {
			return in, fmt.Errorf("scenario JSON: %s must be between 0 and %d, got %d", c.field, c.max, *c.value)
		}
	}
	if len(in.FromStopID) > MaxTextRunes || len(in.ToStopID) > MaxTextRunes {
		return in, fmt.Errorf("scenario JSON: stop IDs are limited to %d characters", MaxTextRunes)
	}
	return in, nil
}

type tripRecord struct {
	id, routeID, serviceID, headsign string
	stops                            []rawStopTime
}

type rawStopTime struct {
	stopID             string
	seq                int
	arrival, departure string
	line               int
}

func readTrips(a *archive, ids ...string) (map[string]*tripRecord, error) {
	trips := make(map[string]*tripRecord, len(ids))
	for _, id := range ids {
		trips[id] = nil
	}
	err := a.eachRow("trips.txt", []string{"route_id", "service_id", "trip_id"}, func(r row) error {
		id := r.get("trip_id")
		t, wanted := trips[id]
		if !wanted {
			return nil
		}
		if t != nil {
			return r.errorf("trip_id %q appears twice", id)
		}
		trips[id] = &tripRecord{id: id, routeID: r.get("route_id"), serviceID: r.get("service_id"), headsign: r.get("trip_headsign")}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if trips[id] == nil {
			return nil, fmt.Errorf("trip_id %q is not in trips.txt", id)
		}
	}
	return trips, nil
}

type routeRecord struct {
	short, long, color string
	kind               int
}

func readRoutes(a *archive, trips map[string]*tripRecord) (map[string]routeRecord, error) {
	want := make(map[string]bool)
	for _, t := range trips {
		want[t.routeID] = true
	}
	routes := make(map[string]routeRecord)
	err := a.eachRow("routes.txt", []string{"route_id", "route_type"}, func(r row) error {
		id := r.get("route_id")
		if !want[id] {
			return nil
		}
		kind, err := strconv.Atoi(r.get("route_type"))
		if err != nil {
			return r.errorf("route_type %q is not a number", r.get("route_type"))
		}
		routes[id] = routeRecord{short: r.get("route_short_name"), long: r.get("route_long_name"), color: hexColor(r.get("route_color")), kind: kind}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, t := range trips {
		if _, ok := routes[t.routeID]; !ok {
			return nil, fmt.Errorf("route_id %q (trip %q) is not in routes.txt", t.routeID, t.id)
		}
	}
	return routes, nil
}

func readStopTimes(a *archive, trips map[string]*tripRecord) error {
	return a.eachRow("stop_times.txt", []string{"trip_id", "stop_id", "stop_sequence"}, func(r row) error {
		t := trips[r.get("trip_id")]
		if t == nil {
			return nil
		}
		seq, err := strconv.Atoi(r.get("stop_sequence"))
		if err != nil || seq < 0 {
			return r.errorf("stop_sequence %q is not a non-negative integer", r.get("stop_sequence"))
		}
		if len(t.stops) >= MaxStopsPerTrip {
			return r.errorf("trip %q has more than %d stops", t.id, MaxStopsPerTrip)
		}
		t.stops = append(t.stops, rawStopTime{
			stopID: r.get("stop_id"), seq: seq,
			arrival: r.get("arrival_time"), departure: r.get("departure_time"), line: r.line,
		})
		return nil
	})
}

type stopRecord struct {
	name, lat, lon, parent string
}

func readStops(a *archive) (map[string]stopRecord, error) {
	stops := make(map[string]stopRecord)
	err := a.eachRow("stops.txt", []string{"stop_id"}, func(r row) error {
		stops[r.get("stop_id")] = stopRecord{name: r.get("stop_name"), lat: r.get("stop_lat"), lon: r.get("stop_lon"), parent: r.get("parent_station")}
		return nil
	})
	return stops, err
}

func readSource(a *archive, feedName string) (Source, error) {
	src := Source{Feed: clip(feedName)}
	err := a.eachRow("agency.txt", nil, func(r row) error {
		if src.Agency == "" {
			src.Agency, src.Timezone = clip(r.get("agency_name")), clip(r.get("agency_timezone"))
		}
		return nil
	})
	if err != nil && !isMissing(err) {
		return src, err
	}
	err = a.eachRow("feed_info.txt", nil, func(r row) error {
		if src.FeedVersion == "" {
			src.FeedVersion = clip(r.get("feed_version"))
		}
		return nil
	})
	if err != nil && !isMissing(err) {
		return src, err
	}
	return src, nil
}

func buildTrip(t *tripRecord, routes map[string]routeRecord, stops map[string]stopRecord) (Trip, error) {
	if len(t.stops) < 2 {
		return Trip{}, fmt.Errorf("trip %q needs at least two stop_times, found %d", t.id, len(t.stops))
	}
	if len(t.id) > MaxTextRunes {
		return Trip{}, fmt.Errorf("trip_id %q is longer than %d characters", t.id, MaxTextRunes)
	}
	sort.SliceStable(t.stops, func(i, j int) bool { return t.stops[i].seq < t.stops[j].seq })
	route := routes[t.routeID]
	trip := Trip{
		TripID: t.id, RouteID: t.routeID, RouteShortName: clip(route.short), RouteLongName: clip(route.long),
		RouteType: route.kind, RouteColor: route.color, Headsign: clip(t.headsign), ServiceID: clip(t.serviceID),
	}
	if trip.RouteShortName == "" {
		trip.RouteShortName = clip(t.routeID)
	}
	timed := make([]bool, len(t.stops))
	for i, s := range t.stops {
		if i > 0 && s.seq == t.stops[i-1].seq {
			return Trip{}, fmt.Errorf("trip %q repeats stop_sequence %d", t.id, s.seq)
		}
		st, ok := stops[s.stopID]
		if !ok {
			return Trip{}, fmt.Errorf("trip %q visits stop_id %q, which is not in stops.txt", t.id, s.stopID)
		}
		if len(s.stopID) > MaxTextRunes {
			return Trip{}, fmt.Errorf("stop_id %q is longer than %d characters", s.stopID, MaxTextRunes)
		}
		lat, lon, err := coords(st)
		if err != nil {
			return Trip{}, fmt.Errorf("stop %q: %w", s.stopID, err)
		}
		out := StopTime{StopID: s.stopID, Name: clip(st.name), Lat: lat, Lon: lon, Sequence: s.seq}
		if out.Name == "" {
			out.Name = s.stopID
		}
		arr, dep := s.arrival, s.departure
		if arr == "" {
			arr = dep
		}
		if dep == "" {
			dep = arr
		}
		if arr != "" {
			if out.Arrival, err = ParseTime(arr); err != nil {
				return Trip{}, fmt.Errorf("stop_times.txt line %d: %w", s.line, err)
			}
			if out.Departure, err = ParseTime(dep); err != nil {
				return Trip{}, fmt.Errorf("stop_times.txt line %d: %w", s.line, err)
			}
			timed[i] = true
		}
		trip.Stops = append(trip.Stops, out)
	}
	if !timed[0] || !timed[len(timed)-1] {
		return Trip{}, fmt.Errorf("trip %q needs times at its first and last stops", t.id)
	}
	interpolate(trip.Stops, timed)
	for i := range trip.Stops {
		s := &trip.Stops[i]
		if s.Departure < s.Arrival {
			return Trip{}, fmt.Errorf("trip %q departs stop_sequence %d before it arrives", t.id, s.Sequence)
		}
		if i > 0 && s.Arrival < trip.Stops[i-1].Departure {
			return Trip{}, fmt.Errorf("trip %q goes back in time at stop_sequence %d", t.id, s.Sequence)
		}
		s.ArrivalText, s.DepartureText = FormatTime(s.Arrival), FormatTime(s.Departure)
	}
	return trip, nil
}

// interpolate fills stops without times (GTFS non-timepoints) by distance
// between the timed stops on either side.
func interpolate(stops []StopTime, timed []bool) {
	prev := 0
	for i := 1; i < len(stops); i++ {
		if !timed[i] {
			continue
		}
		if gap := i - prev; gap > 1 {
			cum := make([]float64, gap+1)
			for k := 1; k <= gap; k++ {
				cum[k] = cum[k-1] + meters(stops[prev+k-1], stops[prev+k])
			}
			span := float64(stops[i].Arrival - stops[prev].Departure)
			for k := 1; k < gap; k++ {
				frac := float64(k) / float64(gap)
				if cum[gap] > 0 {
					frac = cum[k] / cum[gap]
				}
				at := stops[prev].Departure + int(math.Round(span*frac))
				stops[prev+k].Arrival, stops[prev+k].Departure, stops[prev+k].Interpolated = at, at, true
			}
		}
		prev = i
	}
}

// resolveInterchange returns the feeder stop riders leave from and the bus
// stop they walk to. Stops missing from the scenario are inferred: the same
// stop, then a shared parent station, then the closest pair within 1 km.
func resolveInterchange(in scenarioInput, feeder, bus Trip, stops map[string]stopRecord) (string, string, error) {
	if in.FromStopID != "" && indexOf(feeder, in.FromStopID) < 0 {
		return "", "", fmt.Errorf("from_stop_id %q is not a stop of feeder trip %q", in.FromStopID, feeder.TripID)
	}
	if in.ToStopID != "" && indexOf(bus, in.ToStopID) < 0 {
		return "", "", fmt.Errorf("to_stop_id %q is not a stop of bus trip %q", in.ToStopID, bus.TripID)
	}
	if in.FromStopID != "" && in.ToStopID != "" {
		return in.FromStopID, in.ToStopID, nil
	}
	best, from, to := math.Inf(1), "", ""
	for _, f := range feeder.Stops {
		if in.FromStopID != "" && f.StopID != in.FromStopID {
			continue
		}
		fp := stops[f.StopID].parent
		for _, b := range bus.Stops {
			if in.ToStopID != "" && b.StopID != in.ToStopID {
				continue
			}
			bp := stops[b.StopID].parent
			var score float64
			switch {
			case f.StopID == b.StopID:
				score = -2
			case fp != "" && (fp == bp || fp == b.StopID), bp != "" && bp == f.StopID:
				score = -1
			default:
				score = meters(f, b)
			}
			if score < best {
				best, from, to = score, f.StopID, b.StopID
			}
		}
	}
	if best > maxInferMeters {
		return "", "", errors.New("couldn't find where the two trips meet within 1 km; set from_stop_id and to_stop_id in the scenario JSON")
	}
	return from, to, nil
}

func interchangeName(fromID string, feeder Trip, stops map[string]stopRecord) string {
	if parent := stops[fromID].parent; parent != "" {
		if p, ok := stops[parent]; ok && p.name != "" {
			return clip(p.name)
		}
	}
	return feeder.Stops[indexOf(feeder, fromID)].Name
}

func indexOf(t Trip, stopID string) int {
	for i, s := range t.Stops {
		if s.StopID == stopID {
			return i
		}
	}
	return -1
}

func coords(st stopRecord) (float64, float64, error) {
	lat, err1 := strconv.ParseFloat(st.lat, 64)
	lon, err2 := strconv.ParseFloat(st.lon, 64)
	if err1 != nil || err2 != nil || math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, fmt.Errorf("stop_lat %q and stop_lon %q are not valid coordinates", st.lat, st.lon)
	}
	return lat, lon, nil
}

// meters is the great-circle distance between two stops.
func meters(a, b StopTime) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat, dLon := (b.Lat-a.Lat)*rad, (b.Lon-a.Lon)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(h)))
}

func hexColor(s string) string {
	if len(s) != 6 {
		return ""
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return ""
		}
	}
	return strings.ToUpper(s)
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= MaxTextRunes {
		return s
	}
	return string([]rune(s)[:MaxTextRunes])
}
