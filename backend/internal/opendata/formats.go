package opendata

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// row is a record of any format: GeoJSON properties, a JSON object or a CSV line.
type row map[string]any

// str is a value as text, without the placeholders the towns use for "unknown".
func (r row) str(key string) string {
	var s string
	switch v := r[key].(type) {
	case string:
		s = strings.Join(strings.Fields(v), " ")
	case json.Number:
		s = strings.TrimSuffix(v.String(), ".0")
	}
	switch strings.ToUpper(s) {
	case "ND", "N.D.", "N_D", "SNC", "S.N.C.", "-", "NESSUNA", "NULL":
		return ""
	}
	return s
}

func (r row) float(key string) float64 {
	f, err := strconv.ParseFloat(strings.Replace(r.str(key), ",", ".", 1), 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// int is the number a value starts with ("2200 POSTI AUTO"), or 0.
func (r row) int(key string) int {
	s := r.str(key)
	end := strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' })
	if end >= 0 {
		s = s[:end]
	}
	n, err := strconv.Atoi(s)
	if err != nil || n > 100_000 {
		return 0
	}
	return n
}

// facts are the values with a label, in order; the empty ones are left out.
func (r row) facts(pairs ...string) [][2]string {
	out := [][2]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if v := r.str(pairs[i]); v != "" {
			out = append(out, [2]string{pairs[i+1], v})
		}
	}
	return out
}

// geometry is a GeoJSON geometry inside a record, or nil.
func (r row) geometry(key string) *geometry {
	var g geometry
	if b, err := json.Marshal(r[key]); err != nil || json.Unmarshal(b, &g) != nil {
		return nil
	}
	return &g
}

// join puts together the parts that are not empty.
func join(sep string, parts ...string) string {
	out := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

// unzip returns the first GeoJSON of an archive, or the file itself.
func unzip(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("PK")) {
		return b, nil
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	for _, f := range z.File {
		if strings.HasSuffix(strings.ToLower(f.Name), "json") {
			return content(f)
		}
	}
	return nil, errors.New("no GeoJSON in the archive")
}

// utf8Text is a text in UTF-8: the files that are not come from Windows.
func utf8Text(b []byte) []byte {
	if !utf8.Valid(b) {
		b, _ = charmap.Windows1252.NewDecoder().Bytes(b) // every byte has a character
	}
	return b
}

func decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	d.UseNumber()
	return d.Decode(v)
}

// geometry is a GeoJSON geometry of any type.
type geometry struct {
	Coordinates json.RawMessage `json:"coordinates"`
}

// vertices are its points, in order and without the repeated last one of a ring.
func (g *geometry) vertices() [][2]float64 {
	if g == nil || len(g.Coordinates) == 0 {
		return nil
	}
	var tree any
	if json.Unmarshal(g.Coordinates, &tree) != nil {
		return nil
	}
	var out [][2]float64
	var walk func(v any)
	walk = func(v any) {
		list, _ := v.([]any)
		if len(list) >= 2 {
			x, okX := list[0].(float64)
			y, okY := list[1].(float64)
			if okX && okY {
				out = append(out, [2]float64{x, y})
				return
			}
		}
		for _, item := range list {
			walk(item)
		}
	}
	walk(tree)
	if n := len(out); n > 3 && out[0] == out[n-1] {
		out = out[:n-1]
	}
	return out
}

func centre(points [][2]float64) (x, y float64) {
	if len(points) == 0 {
		return math.NaN(), math.NaN()
	}
	for _, p := range points {
		x += p[0]
		y += p[1]
	}
	return x / float64(len(points)), y / float64(len(points))
}

// geoJSON reads a FeatureCollection, zipped or not: each place is put in the
// middle of its geometry. f returns false for the rows to leave out.
func geoJSON(f func(row) (Place, bool)) func([]byte) ([]Place, error) {
	return func(b []byte) ([]Place, error) {
		b, err := unzip(b)
		if err != nil {
			return nil, err
		}
		var fc struct {
			Features []struct {
				Geometry   *geometry `json:"geometry"`
				Properties row       `json:"properties"`
			} `json:"features"`
		}
		if err := decode(b, &fc); err != nil {
			return nil, err
		}
		out := make([]Place, 0, len(fc.Features))
		for _, x := range fc.Features {
			if p, ok := f(x.Properties); ok {
				p.X, p.Y = centre(x.Geometry.vertices())
				out = append(out, p)
			}
		}
		return out, nil
	}
}

// records reads a JSON array of objects (the Socrata API of Regione Lombardia).
func records(f func(row) (Place, bool)) func([]byte) ([]Place, error) {
	return func(b []byte) ([]Place, error) {
		var rows []row
		if err := decode(b, &rows); err != nil {
			return nil, err
		}
		return collect(rows, f), nil
	}
}

// table reads a CSV file with a header, in lower case for the mapping functions;
// the separator is the most frequent one.
func table(f func(row) (Place, bool)) func([]byte) ([]Place, error) {
	return func(b []byte) ([]Place, error) {
		b = utf8Text(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
		head, _, _ := bytes.Cut(b, []byte("\n"))
		r := csv.NewReader(bytes.NewReader(b))
		r.LazyQuotes, r.FieldsPerRecord = true, -1
		if bytes.Count(head, []byte(";")) > bytes.Count(head, []byte(",")) {
			r.Comma = ';'
		}
		lines, err := r.ReadAll()
		if err != nil {
			return nil, err
		}
		if len(lines) < 2 {
			return nil, fmt.Errorf("not a table: %.80q", b)
		}
		rows := make([]row, 0, len(lines)-1)
		for _, line := range lines[1:] {
			x := row{}
			for i, name := range lines[0] {
				if i < len(line) {
					x[strings.ToLower(strings.TrimSpace(name))] = line[i]
				}
			}
			rows = append(rows, x)
		}
		return collect(rows, f), nil
	}
}

func collect(rows []row, f func(row) (Place, bool)) []Place {
	out := make([]Place, 0, len(rows))
	for _, r := range rows {
		if p, ok := f(r); ok {
			out = append(out, p)
		}
	}
	return out
}

// at sets the position from two columns. The place is left out when one of the
// conditions is false.
func at(p Place, r row, lon, lat string, conditions ...bool) (Place, bool) {
	p.X, p.Y = r.float(lon), r.float(lat)
	return p, !slices.Contains(conditions, false)
}
