// Package opendata reads the lists of parkings, bicycle racks, disabled spaces
// and ticket machines that Italian towns publish as open data, to compare them
// with OpenStreetMap. The list of datasets is in sources.go.
package opendata

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Version changes when the same file gives different places, so that every
// dataset is read again.
const Version = 1

// Kind is what a dataset lists.
type Kind int16

const (
	Bicycle Kind = iota
	Car
	Disabled
	Motorcycle
	Meter
)

// Kinds are the API names, by Kind.
var Kinds = [...]string{"bicycle", "car", "disabled", "motorcycle", "meter"}

func (k Kind) String() string { return Kinds[k] }

// Place is one row of a dataset.
type Place struct {
	Ref      string      `json:"ref"` // unique in the dataset
	X, Y     float64     `json:"-"`   // in the dataset's reference system (Source.SRID)
	Capacity int         `json:"capacity"`
	Name     string      `json:"name"`
	Address  string      `json:"address"`
	Mixed    bool        `json:"mixed"` // bicycles and motorcycles together
	Facts    [][2]string `json:"facts"` // what else the dataset says, label and value
}

// Licence of a dataset. Only the values of an Open one can go to OSM: CC BY 4.0
// needs a waiver from the publisher.
type Licence struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Open bool   `json:"osm_compatible"`
}

var (
	ccby = Licence{"CC BY 4.0", "https://creativecommons.org/licenses/by/4.0/deed.it", false}
	cc0  = Licence{"CC0 1.0", "https://creativecommons.org/publicdomain/zero/1.0/deed.it", true}
	iodl = Licence{"IODL 2.0", "https://www.dati.gov.it/iodl/2.0/", true}
	// Written so in the catalogue, without a licence.
	public = Licence{"Pubblico Dominio", "https://creativecommons.org/publicdomain/mark/1.0/deed.it", true}
)

// Source is a dataset.
type Source struct {
	Key       string
	Title     string // what it lists, in Italian
	Town      string
	Publisher string
	Kind      Kind
	URL       string // the file
	File      string // a copy in static/, for files in formats not read here
	Page      string // its page for people
	Licence   Licence
	SRID      int    // 4326 when 0
	AsOf      string // when the data was collected, if it is not kept up to date
	// Partial: it lists only some of the objects of the area, so what it
	// lacks says nothing about OSM.
	Partial bool
	latest  func([]byte) (string, error) // finds the file when URL is the list of the files
	parse   func([]byte) ([]Place, error)
}

// ByKey returns the source with this key, or nil.
func ByKey(key string) *Source {
	i := slices.IndexFunc(Sources, func(s Source) bool { return s.Key == key })
	if i < 0 {
		return nil
	}
	return &Sources[i]
}

//go:embed static/*.csv
var static embed.FS

const maxSize = 64 << 20

// Fetch downloads and reads a source. The hash tells whether the file changed.
func (s *Source) Fetch(ctx context.Context, client *http.Client, userAgent string) (places []Place, hash string, err error) {
	body, err := s.read(ctx, client, userAgent)
	if err != nil {
		return nil, "", err
	}
	if places, err = s.Parse(body); err != nil {
		return nil, "", err
	}
	// Not of the file: some have the time or the free spaces of the moment.
	sum := sha256.Sum256(fmt.Appendf(nil, "%+v", places))
	return places, fmt.Sprintf("%d:%s", Version, hex.EncodeToString(sum[:8])), nil
}

// Current reports whether a hash comes from this version of the program.
func Current(hash string) bool { return strings.HasPrefix(hash, fmt.Sprintf("%d:", Version)) }

func (s *Source) read(ctx context.Context, client *http.Client, userAgent string) ([]byte, error) {
	if s.File != "" {
		return static.ReadFile("static/" + s.File)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	body, err := get(ctx, client, userAgent, s.URL)
	if err != nil || s.latest == nil {
		return body, err
	}
	url, err := s.latest(body)
	if err != nil {
		return nil, err
	}
	return get(ctx, client, userAgent, url)
}

func get(ctx context.Context, client *http.Client, userAgent, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err == nil && len(b) > maxSize {
		err = errors.New("file too large")
	}
	return b, err
}

// Parse reads the file of a source. Rows without a position are left out, and
// every place gets a reference of its own.
func (s *Source) Parse(body []byte) ([]Place, error) {
	all, err := s.parse(body)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	seen := map[string]int{}
	for _, p := range all {
		if !s.plausible(p.X, p.Y) {
			continue
		}
		p.Ref = strings.TrimSpace(p.Ref)
		if p.Ref == "" { // by position, so that it stays the same while the others change
			p.Ref = s.position(p.X, p.Y)
		}
		seen[p.Ref]++
		if n := seen[p.Ref]; n > 1 {
			p.Ref = fmt.Sprintf("%s~%d", p.Ref, n)
		}
		if p.Facts == nil {
			p.Facts = [][2]string{}
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no places with a position among %d rows", len(all))
	}
	return out, nil
}

// plausible leaves out missing (0, 0) and broken positions.
func (s *Source) plausible(x, y float64) bool {
	if math.IsNaN(x) || math.IsNaN(y) {
		return false
	}
	if s.EPSG() == 4326 {
		return x > 6 && x < 19 && y > 35 && y < 48
	}
	return x > 200_000 && x < 3_000_000 && y > 3_900_000 && y < 5_300_000
}

func (s *Source) position(x, y float64) string {
	if s.EPSG() == 4326 {
		return fmt.Sprintf("%.5f,%.5f", x, y)
	}
	return fmt.Sprintf("%.0f,%.0f", x, y)
}

// EPSG is the code of the reference system of the positions.
func (s *Source) EPSG() int {
	if s.SRID == 0 {
		return 4326
	}
	return s.SRID
}
