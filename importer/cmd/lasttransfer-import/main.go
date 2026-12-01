// Command lasttransfer-import reads two trips from a GTFS Schedule ZIP and a
// scenario JSON and writes the normalized scenario JSON that the Last
// Transfer web app accepts.
//
//	lasttransfer-import -feed gtfs.zip -scenario scenario.json \
//	    -feeder-trip R1-2335 -bus-trip N2-2350 -o normalized.json
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/Nicod3mo/Last-Transfer/importer"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("lasttransfer-import: ")
	def := importer.DefaultLimits()

	feed := flag.String("feed", "", "GTFS Schedule ZIP to read (required)")
	scenario := flag.String("scenario", "", "scenario JSON with walk_seconds, transferring_riders and onboard_passengers (required)")
	feederTrip := flag.String("feeder-trip", "", "trip_id of the incoming train (required)")
	busTrip := flag.String("bus-trip", "", "trip_id of the bus that may hold (required)")
	out := flag.String("o", "", "write the normalized scenario here instead of standard output")
	maxZip := flag.Int64("max-zip-mib", def.MaxArchiveBytes/importer.MiB, "largest feed ZIP accepted, in MiB")
	maxFile := flag.Int64("max-file-mib", def.MaxFileBytes/importer.MiB, "largest uncompressed size of any one feed file, in MiB")
	maxTotal := flag.Int64("max-total-mib", def.MaxTotalBytes/importer.MiB, "largest uncompressed size of all feed files read, in MiB")
	maxRatio := flag.Int64("max-ratio", def.MaxRatio, "largest uncompressed:compressed ratio for feed files over 1 MiB")
	maxEntries := flag.Int("max-entries", def.MaxEntries, "most entries allowed in the feed ZIP")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: lasttransfer-import -feed gtfs.zip -scenario scenario.json -feeder-trip ID -bus-trip ID [-o out.json]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *feed == "" || *scenario == "" || *feederTrip == "" || *busTrip == "" || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}

	limits := def
	limits.MaxArchiveBytes = *maxZip * importer.MiB
	limits.MaxFileBytes = *maxFile * importer.MiB
	limits.MaxTotalBytes = *maxTotal * importer.MiB
	limits.MaxRatio = *maxRatio
	limits.MaxEntries = *maxEntries

	s, err := importer.ImportFiles(*feed, *scenario, importer.Options{
		FeederTripID: *feederTrip,
		BusTripID:    *busTrip,
		Limits:       limits,
	})
	if err != nil {
		log.Fatal(err)
	}
	data, err := s.JSON()
	if err != nil {
		log.Fatal(err)
	}
	if *out == "" {
		if _, err := os.Stdout.Write(data); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "wrote %s: %s at %s, %d s walk, %d transferring, %d aboard\n",
		*out, s.Name, s.Interchange.Name, s.Interchange.WalkSeconds, s.Riders.Transferring, s.Riders.Onboard)
}
