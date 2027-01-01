package opendata

import (
	"archive/zip"
	"bytes"
	"context"
	"reflect"
	"testing"
)

func parse(t *testing.T, key, body string) []Place {
	t.Helper()
	places, err := ByKey(key).Parse([]byte(body))
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return places
}

func TestFormats(t *testing.T) {
	// GeoJSON; a row without a position is left out.
	got := parse(t, "bologna-rastrelliere", `{"features": [
		{"geometry": {"type": "Point", "coordinates": [11.348, 44.498]}, "properties": {"id": "47", "nomevia": "Borgo di S.Pietro (Via)", "civico": "4/a", "numposti": 12}},
		{"geometry": null, "properties": {"id": "48"}}]}`)
	want := []Place{{Ref: "47", X: 11.348, Y: 44.498, Capacity: 12, Address: "Via Borgo di S.Pietro, 4/a", Facts: [][2]string{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GeoJSON: %+v", got)
	}

	// Zipped GeoJSON with an area, put in its middle.
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("parcheggi.geojson")
	f.Write([]byte(`{"features": [{"geometry": {"type": "Polygon", "coordinates": [[[664000, 5100000], [664010, 5100000], [664010, 5100020], [664000, 5100020], [664000, 5100000]]]},
		"properties": {"id": 9, "fumetto": "parcheggio Monte Baldo", "sosta": "gratuita", "stalli auto": 137}}]}`))
	z.Close()
	if p := parse(t, "trento-attestamento", b.String())[0]; p.Ref != "9" || p.X != 664005 || p.Y != 5100010 || p.Capacity != 137 || p.Name != "Parcheggio Monte Baldo" {
		t.Errorf("zipped GeoJSON: %+v", p)
	}

	// CSV with a byte order mark; places without a reference, one repeated.
	got = parse(t, "brescia-parcheggi", "\xef\xbb\xbfNome Parcheggio,Posti Totali,Latitudine,Longitudine\nRandaccio,153,45.5445,10.2133\nRandaccio,10,45.5445,10.2133\nAltrove,1,0,0\n")
	if len(got) != 2 || got[0].Ref != "10.21330,45.54450" || got[1].Ref != "10.21330,45.54450~2" || got[0].Capacity != 153 {
		t.Errorf("CSV: %+v", got)
	}
	// CSV with semicolons and the geometry in a column; 0 spaces means removed.
	got = parse(t, "cesena-disabili", `OBJECTID;COD_IMP;NOME_VIA;CIVICO;NR_POSTI;SHAPE
30;20480;VIA DELLE AMARENE; ;2;"{""coordinates"":[756851.2,4897677.0],""type"":""Point""}"
31;20481;VIA ROMA;3;0;"{""coordinates"":[756851.2,4897677.0],""type"":""Point""}"
`)
	if len(got) != 1 || got[0].Address != "Via delle Amarene" || got[0].Capacity != 2 || got[0].X != 756851.2 {
		t.Errorf("CSV with geometry: %+v", got)
	}

	// Socrata.
	got = parse(t, "bergamo-rastrelliere", `[{"id_ras": "1", "stalli": "8", "stato_uso": "1 - buono", "longitude": "9.63968", "latitude": "45.66548"}]`)
	if p := got[0]; p.Ref != "1" || p.Capacity != 8 || !reflect.DeepEqual(p.Facts, [][2]string{{"Stato", "buono"}}) {
		t.Errorf("Socrata: %+v", p)
	}

	for _, body := range []string{"", "<html>", "[]", `{"features": []}`} {
		for _, key := range []string{"bologna-rastrelliere", "bergamo-rastrelliere", "brescia-parcheggi", "bergamo-moto"} {
			if p, err := ByKey(key).Parse([]byte(body)); err == nil {
				t.Errorf("%s reads %q as %v", key, body, p)
			}
		}
	}
}

// Two motorcycle spaces side by side are one parking; the third is far, the
// fourth is for cars.
func TestStalls(t *testing.T) {
	stall := func(kind, x0, x1 string) string {
		return `{"sigla": "` + kind + `", "the_geom": {"type": "MultiPolygon", "coordinates": [[[[` + x0 + `, 45.69], [` + x1 + `, 45.69], [` + x1 + `, 45.69002], [` + x0 + `, 45.69002], [` + x0 + `, 45.69]]]]}}`
	}
	got := parse(t, "bergamo-moto", "["+stall("M", "9.68", "9.68001")+","+stall("M", "9.68001", "9.68002")+","+stall("M", "9.681", "9.68101")+","+stall("L", "9.68002", "9.68003")+"]")
	if len(got) != 2 || got[0].Capacity != 2 || got[1].Capacity != 1 || got[0].Ref != "9.68001,45.69001" {
		t.Errorf("%+v", got)
	}
}

func TestStatic(t *testing.T) {
	for _, s := range Sources {
		if s.File == "" {
			continue
		}
		places, hash, err := s.Fetch(context.Background(), nil, "")
		if err != nil || len(places) < 800 || !Current(hash) {
			t.Errorf("%s: %d places, hash %s, %v", s.Key, len(places), hash, err)
		}
	}
}

func TestNewestCSV(t *testing.T) {
	url, err := newestCSV([]byte(`{"result": {"resources": [
		{"name": "20260722 PARCOMETRI.csv", "format": "CSV", "url": "https://dati.comune.roma.it/catalog/b"},
		{"name": "20260731 PARCOMETRI.csv", "format": "CSV", "url": "https://dati.comune.roma.it/catalog/c"},
		{"name": "20260812 PARCOMETRI.json", "format": "JSON", "url": "https://dati.comune.roma.it/catalog/d"},
		{"name": "20270101 PARCOMETRI.csv", "format": "CSV", "url": "https://example.com/e"}]}}`))
	if err != nil || url != "https://dati.comune.roma.it/catalog/c" {
		t.Error(url, err)
	}
}

func TestAddress(t *testing.T) {
	for _, c := range [][3]string{
		{"VIA BORGARO", "64 A", "Via Borgaro, 64 a"}, {"Via DEL MACELLO", "", "Via del Macello"}, {"Via Olanda", "0", "Via Olanda"},
		{"corso duca degli abruzzi", "23", "Corso duca degli abruzzi, 23"}, {"", "5", ""}, {"via don Crippa (interrato)", "", "Via don Crippa (interrato)"},
		{"PIAZZA SANT'ANNA", "", "Piazza Sant'Anna"},
	} {
		if got := address(c[0], c[1]); got != c[2] {
			t.Errorf("%q %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
