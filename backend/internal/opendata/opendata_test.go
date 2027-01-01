package opendata

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"strings"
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

	// CSV with a point as text.
	got = parse(t, "modena-disabili", "FID,GID,SHAPE,COD_VIA,NOME_VIA,CIVICO,ESPONENTE\n"+
		"a.1,1,POINT (1650557.809 4952452.7056),4757,VIA MARIANNA SALTINI,,\na.2,2,POINT (1650629.7666 4952570.8859),1017,VIA FERRUCCIO CAMBI,120,A  \na.3,3,POINT (1 1),1017,VIA FERRUCCIO CAMBI,1,\n")
	if len(got) != 2 || got[0].X != 1650557.809 || got[0].Y != 4952452.7056 || got[1].Ref != "2" || got[1].Address != "Via Ferruccio Cambi, 120a" {
		t.Errorf("CSV with a point: %+v", got)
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

// The tables of the towns around Vicenza, in Windows' encoding.
func TestTownParkings(t *testing.T) {
	got := parse(t, "malo-parcheggi", "\"ID\";\"Nome_struttura\";\"Indirizzo\";\"Civico\";\"Posti_a_pagamento\";\"Posti_liberi\";\"Posti_totale\";\"Note\";\"Longitudine\";\"Latitudine\";\r\n"+
		"\"MLO12\";\"Parcheggio di via C\xe0 Serena\";\"VIA C\xc0 SERENA\";\"n.d.\";\"0\";\"4\";\"4\";\"n.d.\";\"11.422249\";\"45.653924\";\r\n")
	want := []Place{{Ref: "MLO12", X: 11.422249, Y: 45.653924, Capacity: 4, Name: "Parcheggio di via Cà Serena", Address: "Via Cà Serena", Facts: [][2]string{{"Liberi", "4"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	got = parse(t, "pove-parcheggi", "titolo;id;latitudine;longitudine;numero_posti\n;;;;\nPove - Piazzale degli alpini;;45.799398;11.728422;105\n")
	if len(got) != 1 || got[0].Name != "Piazzale degli alpini" || got[0].Capacity != 105 {
		t.Errorf("%+v", got)
	}
}

// Free spaces change all the time: the places, and so the hash, do not.
func TestGarages(t *testing.T) {
	got := parse(t, "torino-parcheggi", `<?xml version="1.0" encoding="utf-8"?><traffic_data xmlns="https://simone.5t.torino.it/ns/traffic_data.xsd">
		<PK_data Name="D'AZEGLIO GALILEI" ID="4" status="1" Total="223" Free="120" lat="45.042894" lng="7.677542"/>
		<PK_data Name="CAIO MARIO CAMPER" ID="9" Total="50" lat="45.03" lng="7.64"/></traffic_data>`)
	want := []Place{{Ref: "4", X: 7.677542, Y: 45.042894, Capacity: 223, Name: "D'Azeglio Galilei", Facts: [][2]string{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestShapefile(t *testing.T) {
	le, be := binary.LittleEndian, binary.BigEndian
	shp := make([]byte, 100)
	record := func(body []byte) {
		shp = be.AppendUint32(shp, 1)
		shp = be.AppendUint32(shp, uint32(len(body)/2))
		shp = append(shp, body...)
	}
	floats := func(b []byte, values ...float64) []byte {
		for _, v := range values {
			b = le.AppendUint64(b, math.Float64bits(v))
		}
		return b
	}
	record(floats(le.AppendUint32(nil, 1), 11.5, 45.5))                                                  // point
	record(floats(le.AppendUint32(append(le.AppendUint32(nil, 8), make([]byte, 32)...), 1), 11.6, 45.6)) // points
	area := le.AppendUint32(le.AppendUint32(append(le.AppendUint32(nil, 5), make([]byte, 32)...), 1), 5) // 1 part, 5 points
	record(floats(le.AppendUint32(area, 0), 11, 45, 11, 45.002, 11.002, 45.002, 11.002, 45, 11, 45))     // area
	record(le.AppendUint32(nil, 0))                                                                      // nothing
	record(floats(le.AppendUint32(nil, 1), 11.5, 45.5))                                                  // deleted

	table := []byte{3, 0, 0, 0, 5, 0, 0, 0, 32 + 3*32 + 1, 0, 1 + 3 + 2 + 5, 0}
	table = append(table, make([]byte, 20)...)
	for _, c := range []struct {
		name string
		size byte
	}{{"GID", 3}, {"N_POSTI", 2}, {"ORIENTAMEN", 5}} {
		d := make([]byte, 32)
		copy(d, c.name)
		d[11], d[16] = 'C', c.size
		table = append(table, d...)
	}
	table = append(table, "\r"+"   1 5a 90\xb0"+"  1712     "+"   3 7     "+"   4 1     "+"*  5 9     "...)

	pack := func(files map[string][]byte) string {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, body := range files {
			f, _ := z.Create(name)
			f.Write(body)
		}
		z.Close()
		return b.String()
	}
	got := parse(t, "vicenza-rastrelliere", pack(map[string][]byte{"Rastrelliere.shp": shp, "Rastrelliere.dbf": table}))
	want := []Place{
		{Ref: "1", X: 11.5, Y: 45.5, Capacity: 5, Facts: [][2]string{{"Disposizione", "a 90°"}}},
		{Ref: "17", X: 11.6, Y: 45.6, Capacity: 12, Facts: [][2]string{}},
		{Ref: "3", X: 11.001, Y: 45.001, Capacity: 7, Facts: [][2]string{}},
	}
	for i := range got {
		got[i].X, got[i].Y = math.Round(got[i].X*1e6)/1e6, math.Round(got[i].Y*1e6)/1e6
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}

	// A broken file is an error, not a crash.
	for n := range shp {
		if p, err := ByKey("vicenza-rastrelliere").Parse([]byte(pack(map[string][]byte{"a.shp": shp[:n], "a.dbf": table}))); err == nil {
			t.Fatalf("shapes cut at %d: %v", n, p)
		}
	}
	for n := range table {
		if p, err := ByKey("vicenza-rastrelliere").Parse([]byte(pack(map[string][]byte{"a.shp": shp, "a.dbf": table[:n]}))); err == nil {
			t.Fatalf("table cut at %d: %v", n, p)
		}
	}
}

func TestPrato(t *testing.T) {
	for _, c := range []struct {
		row  row
		want string
		ok   bool
	}{
		{row{"topo_int": "Area di parcheggio su Via Brasimone", "tipo": "a"}, "Via Brasimone", true},
		{row{"topo_int": "Area di parcheggio tra Via Grancona e Via Bagatti", "tipo": "a"}, "Tra Via Grancona e Via Bagatti", true},
		{row{"topo_int": "Area di parcheggio privata uso pubblico su Via del Gelso", "tipo": "p_a"}, "Via del Gelso", true},
		{row{"topo_int": "Area di parcheggio privata su Via Firenze", "tipo": "a"}, "", false},
		{row{"topo_int": "Piazzale della Corte", "tipo": "ped"}, "", false},
	} {
		if p, ok := pratoParking(c.row); ok != c.ok || ok && p.Address != c.want {
			t.Errorf("%v: %+v %v", c.row, p, ok)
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

func TestStallsLeast(t *testing.T) {
	var rows []string
	for i := range 7 { // five free spaces in a row, one for residents, one free on its own
		kind, x := "L", 9.68+float64(i)*0.00001
		if i == 5 {
			kind = "R"
		} else if i == 6 {
			x += 0.001
		}
		rows = append(rows, fmt.Sprintf(`{"sigla": %q, "the_geom": {"type": "Polygon", "coordinates": [[[%f, 45.69], [%f, 45.69], [%f, 45.69002], [%f, 45.69]]]}}`, kind, x, x+0.00001, x+0.00001, x))
	}
	if got := parse(t, "bergamo-posti-auto", "["+strings.Join(rows, ",")+"]"); len(got) != 1 || got[0].Capacity != 5 {
		t.Errorf("%+v", got)
	}
}

func TestSmallTowns(t *testing.T) {
	got := parse(t, "toscolano-maderno-parcheggi", `[{"id_parcheggio": "1", "ubicazione": "BS,Toscolano Maderno,L312,Viale,Marconi,dato di prossimo caricamento,25088", "latitude": "10.614142", "longitude": "45.641785"},
		{"id_parcheggio": "8", "ubicazione": "", "latitude": "10.596597", "longitude": "45.363523"}]`)
	if len(got) != 1 || got[0].X != 10.614142 || got[0].Address != "Viale Marconi" {
		t.Errorf("%+v", got)
	}
	got = parse(t, "lecco-parcheggi-rosa", `[{"n_stalli": "2", "the_geom": {"type": "Point", "coordinates": [9.40127, 45.85491]}}]`)
	if len(got) != 1 || got[0].X != 9.40127 || got[0].Capacity != 0 || len(got[0].Facts) != 1 {
		t.Errorf("%+v", got)
	}
	got = parse(t, "faentina-parcheggi", `{"features": [{"properties": {"id": 7, "COD_ISTAT": "039018"}, "geometry": {"type": "Point", "coordinates": [1728600, 4908136]}}]}`)
	if len(got) != 1 || got[0].Address != "Solarolo" {
		t.Errorf("%+v", got)
	}
	for in, want := range map[string]string{
		"BS,Berlingo,A799,Via,Roma,12,25030":                                   "Via Roma, 12",
		"Comune:RANZANICO, Indirizzo:Via al Poggio, Civico:/, CAP:24060, a, b": "Via al Poggio",
		"Via Roma": "Via Roma",
	} {
		if got := location(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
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

func TestIndex(t *testing.T) {
	for in, want := range map[string]string{
		"ABRUZZI, VIA 2": "Via Abruzzi, 2", "ARGENTO, G. VIA 14": "Via G. Argento, 14", "D'OTRANTO, GUGLIELMOTTO, VIA 39": "Via Guglielmotto D'Otranto, 39",
		"SIENA, PIAZZALE, 13": "Piazzale Siena, 13", "CORVAGLIA, L. VIA (Parco Tafuro)": "Via L. Corvaglia (Parco Tafuro)", "DEL DELFINO, 3": "Del Delfino, 3",
	} {
		if got := index(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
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
