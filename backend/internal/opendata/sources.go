package opendata

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	bologna   = "https://opendata.comune.bologna.it/"
	lombardia = "https://www.dati.lombardia.it/"
	trento    = "https://gis.comune.trento.it/dbexport?db=base&sc=mobilita&fr=geojson&ly="
	trentino  = "https://dati.trentino.it/dataset/"
	milano    = "https://dati.comune.milano.it/dataset/"
	brescia   = "https://raw.githubusercontent.com/BresciaMobilita/Open-Data/refs/heads/main/Sosta/"
	torino    = "https://www.dati.gov.it/view-dataset/dataset?id="
	roma      = "https://dati.comune.roma.it/catalog/"
)

// Sources are the datasets in use: those with a position for each place. Many
// small towns publish lists with addresses only, which are of no use here.
var Sources = []Source{
	// Bicycle racks.
	{Key: "bologna-rastrelliere", Title: "Rastrelliere per Biciclette", Town: "Bologna", Publisher: "Comune di Bologna", Kind: Bicycle,
		URL:  bologna + "api/v2/catalog/datasets/rastrelliere-per-biciclette/exports/geojson",
		Page: bologna + "explore/dataset/rastrelliere-per-biciclette/information/", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Ref: r.str("id"), Capacity: r.int("numposti"), Address: address(r.str("nomevia"), r.str("civico"))}, true
		})},
	{Key: "milano-biciclette", Title: "Sosta Biciclette", Town: "Milano", Publisher: "Comune di Milano", Kind: Bicycle,
		URL:  milano + "0e2c549c-a329-4b42-aae4-b765182b826a/resource/a82829db-6241-423d-9531-251be5892ba4/download/bike_areesosta.geojson",
		Page: milano + "0e2c549c-a329-4b42-aae4-b765182b826a", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			vehicles := r.str("veicoli")
			return Place{Ref: r.str("id_amat"), Capacity: r.int("stalli_totali"), Address: address(r.str("via_nome"), r.str("num_civico")),
				Mixed: strings.HasPrefix(vehicles, "Condivisa"),
				Facts: append(
					row{"tipo": strings.TrimPrefix(r.str("tipo_man"), "0_"), "dove": strings.TrimPrefix(r.str("ubicazione"), "0_")}.
						facts("tipo", "Tipo", "dove", "Dove"),
					[2]string{"Veicoli", vehicles}),
			}, !strings.Contains(vehicles, "sharing")
		})},
	{Key: "trento-rastrelliere", Title: "Rastrelliere per Biciclette", Town: "Trento", Publisher: "Comune di Trento", Kind: Bicycle,
		URL: trento + "rastrelliere", Page: trentino + "rastrelliere-per-biciclette-open-data", Licence: ccby, SRID: 25832,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Ref: r.str("id"), Capacity: r.int("tot_bici"), Address: r.str("edificio"),
				Facts: r.facts("tipologia", "Tipo", "provenienza", "Stato", "anno", "Anno")}, true
		})},
	{Key: "trento-bici-protette", Title: "Parcheggi Protetti per Biciclette", Town: "Trento", Publisher: "Comune di Trento", Kind: Bicycle,
		URL: trento + "parcheggio_protetto_bike", Page: trentino + "parcheggio-protetto-per-biciclette-open-data", Licence: ccby, SRID: 25832,
		Partial: true,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Name: r.str("park"), Capacity: r.int("posti"), Address: r.str("via"), Facts: r.facts("layer", "Tipo")}, true
		})},
	{Key: "bergamo-rastrelliere", Title: "Rastrelliere per Biciclette", Town: "Bergamo", Publisher: "Comune di Bergamo", Kind: Bicycle,
		URL: socrata("i63c-xrw2"), Page: lombardia + "d/i63c-xrw2", Licence: iodl,
		parse: records(func(r row) (Place, bool) {
			r["tipologia"], r["stato_uso"] = afterDash(r.str("tipologia")), afterDash(r.str("stato_uso"))
			return at(Place{Ref: r.str("id_ras"), Capacity: r.int("stalli"),
				Facts: r.facts("tipologia", "Tipo", "stato_uso", "Stato")}, r, "longitude", "latitude")
		})},
	{Key: "torino-rastrelliere", Title: "Rastrelliere per Biciclette", Town: "Torino", Publisher: "Comune di Torino", Kind: Bicycle,
		File: "torino-rastrelliere.csv", Page: torino + "d3a225a6-83bb-429e-affd-2f3340843504", Licence: ccby, SRID: 3003, AsOf: "2018",
		parse: table(func(r row) (Place, bool) {
			return at(Place{Address: address(r.str("via"), r.str("civico")), Facts: r.facts("archi", "Archi")}, r, "x", "y")
		})},

	// Car parks. The towns list only their own or the paid ones.
	{Key: "bologna-parcheggi", Title: "Parcheggi", Town: "Bologna", Publisher: "Comune di Bologna", Kind: Car, Partial: true,
		URL: bologna + "api/v2/catalog/datasets/parcheggi/exports/geojson", Page: bologna + "explore/dataset/parcheggi/information/", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Name: r.str("name"), Capacity: r.int("posti"), Facts: r.facts("tipologia", "Tipo", "tariffa", "Tariffa")}, true
		})},
	{Key: "milano-parcheggi", Title: "Parcheggi Pubblici", Town: "Milano", Publisher: "Comune di Milano", Kind: Car, Partial: true,
		URL:  milano + "2f4246df-2949-4530-909a-9016652cc8f9/resource/5d418fa5-a0a0-4fd8-92f2-006f1fa6e0df/download/park_pub.geojson",
		Page: milano + "2f4246df-2949-4530-909a-9016652cc8f9", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			r["tipo"] = title(r.str("tipo"))
			return Place{Ref: r.str("id"), Name: r.str("nome"), Capacity: r.int("n_posti"), Address: r.str("indirizzo"), Facts: r.facts("tipo", "Tipo")}, true
		})},
	{Key: "milano-interscambio", Title: "Parcheggi di Interscambio", Town: "Milano", Publisher: "Comune di Milano", Kind: Car, Partial: true,
		URL:  milano + "411cdd38-56f9-4ff1-b369-a2ed04778d84/resource/63c3e729-55e4-4134-a890-6fb900d7920a/download/park_interscambio.geojson",
		Page: milano + "411cdd38-56f9-4ff1-b369-a2ed04778d84", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Name: title(r.str("Nome")), Capacity: r.int("TAB1"), Address: title(r.str("indirizzo"))}, true
		})},
	{Key: "trento-attestamento", Title: "Parcheggi di Attestamento", Town: "Trento", Publisher: "Comune di Trento", Kind: Car, Partial: true,
		URL: trento + "parcheggi_attestamento", Page: trentino + "parcheggi-di-attestamento-e-di-scambio-open-data", Licence: ccby, SRID: 25832,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Ref: r.str("id"), Name: capital(r.str("fumetto")), Capacity: r.int("stalli auto"), Facts: r.facts("sosta", "Sosta")}, true
		})},
	{Key: "cremona-parcheggi", Title: "Parcheggi", Town: "Cremona", Publisher: "Comune di Cremona", Kind: Car, Partial: true,
		URL: socrata("7y78-auhu"), Page: lombardia + "d/7y78-auhu", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			r["tipologia"] = title(r.str("tipologia"))
			return at(Place{Ref: r.str("id_parcheggio"), Address: address(join(" ", r.str("toponimo"), r.str("indirizzo")), r.str("civico")),
				Facts: append(r.facts("tipologia", "Tipo"), fee(r.str("gratuito") == "SI"))}, r, "longitudine", "latitudine")
		})},
	{Key: "brescia-parcheggi", Title: "Parcheggi in Struttura", Town: "Brescia", Publisher: "Brescia Mobilità", Kind: Car, Partial: true,
		URL: brescia + "Parcheggio%20in%20struttura%20-%20Brescia.csv", Page: "https://github.com/BresciaMobilita/Open-Data", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			return at(Place{Name: r.str("nome parcheggio"), Capacity: r.int("posti totali")}, r, "longitudine", "latitudine")
		})},
	{Key: "rho-parcheggi", Title: "Parcheggi", Town: "Rho", Publisher: "Comune di Rho", Kind: Car, Partial: true,
		URL: socrata("ad9j-ie4s"), Page: lombardia + "d/ad9j-ie4s", Licence: ccby,
		parse: once(records(func(r row) (Place, bool) {
			r["gratuito"] = strings.TrimRight(r.str("gratuito"), " *")
			return at(Place{Name: r.str("id_parcheggio"), Address: address(r.str("indirizzo"), r.str("civico")),
				Facts: r.facts("tipologia", "Tipo", "gratuito", "Tariffa")}, r, "longitude", "latitude")
		}))},
	{Key: "lissone-parcheggi", Title: "Parcheggi a Pagamento", Town: "Lissone", Publisher: "Comune di Lissone", Kind: Car, Partial: true, AsOf: "2018",
		URL: socrata("wq23-g3rq"), Page: lombardia + "d/wq23-g3rq", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id_paracheggio"), Address: address(join(" ", r.str("toponimo"), r.str("indirizzo")), r.str("civico")),
				Facts: append(r.facts("tipologia", "Tipo"), fee(r.str("gratuito") == "SI"))}, r, "longitudine", "latitudine")
		})},
	{Key: "monza-parcheggi", Title: "Parcheggi con Parcometri", Town: "Monza", Publisher: "Monza Mobilità", Kind: Car, Partial: true, AsOf: "2016",
		URL: socrata("ptzd-csaz"), Page: lombardia + "d/ptzd-csaz", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Name: r.str("aree_sosta_blu"), Capacity: r.int("posti_auto"),
				Facts: r.facts("numero_parcometri", "Parcometri")}, r, "longitudine", "latitudine")
		})},

	// Spaces for disabled people.
	{Key: "bologna-disabili", Title: "Posti per Disabili", Town: "Bologna", Publisher: "Comune di Bologna", Kind: Disabled,
		URL:  bologna + "api/v2/catalog/datasets/sosta-veicoli-a-servizio-di-persone-disabili-h/exports/geojson",
		Page: bologna + "explore/dataset/sosta-veicoli-a-servizio-di-persone-disabili-h/information/", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			r["disposti"] = capital(strings.ToLower(r.str("disposti")))
			return Place{Capacity: r.int("numero"), Address: address(title(r.str("via")), r.str("civico")), Facts: r.facts("disposti", "Disposizione")}, true
		})},
	{Key: "torino-disabili", Title: "Posti per Disabili", Town: "Torino", Publisher: "Comune di Torino", Kind: Disabled,
		File: "torino-disabili.csv", Page: torino + "d4322ee8-574a-4f6c-bbcc-38bcefaec669", Licence: ccby, SRID: 3003, AsOf: "maggio 2019",
		parse: table(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id"), Capacity: r.int("posti"), Address: address(r.str("via"), r.str("civico"))}, r, "x", "y")
		})},
	{Key: "bergamo-disabili", Title: "Posti per Disabili", Town: "Bergamo", Publisher: "Comune di Bergamo", Kind: Disabled,
		URL: socrata("xp57-9ch7"), Page: lombardia + "d/xp57-9ch7", Licence: iodl, parse: stalls("sigla", "H", 1.5)},
	{Key: "livorno-disabili", Title: "Posti per Disabili", Town: "Livorno", Publisher: "Comune di Livorno", Kind: Disabled,
		URL:  "https://livornosit.ldpgis.it/metarepo2/api/datasets/parcheggi_riservati_disabili/download",
		Page: torino + "727a7ba2-f043-47ca-b6f0-8576a19539c6", Licence: ccby, SRID: 3003,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Address: address(r.str("indirizzo"), r.str("civ. rif."))}, true
		})},
	{Key: "cesena-disabili", Title: "Posti per Disabili", Town: "Cesena", Publisher: "Comune di Cesena", Kind: Disabled,
		URL:  "https://servizisit.unionevallesavio.it/geonextservices/gnsvcopendata/csv/1/OD_SOSTA_DISABILI_SDO",
		Page: torino + "4328efcd-5621-4d07-9184-f8f3daabb379", Licence: ccby, SRID: 25832,
		parse: table(func(r row) (Place, bool) {
			var g geometry
			if json.Unmarshal([]byte(r.str("shape")), &g) != nil {
				return Place{}, false
			}
			p := Place{Ref: r.str("cod_imp"), Capacity: r.int("nr_posti"), Address: address(r.str("nome_via"), r.str("civico"))}
			p.X, p.Y = centre(g.vertices())
			return p, p.Capacity > 0 // 0: a sign without spaces any more
		})},
	{Key: "trento-disabili", Title: "Posti per Disabili", Town: "Trento", Publisher: "Comune di Trento", Kind: Disabled,
		URL: trento + "parcheggi_disabili", Page: trentino + "parcheggi-disabili-open-data", Licence: ccby, SRID: 25832,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Ref: r.str("pk"), Capacity: 1, Address: address(r.str("indirizzo"), r.str("civico")),
				Facts: r.facts("survey:date", "Rilevato", "proprietario", "Proprietario")}, true
		})},
	{Key: "cremona-disabili", Title: "Posti per Disabili", Town: "Cremona", Publisher: "Comune di Cremona", Kind: Disabled,
		URL: socrata("bmxa-nmtm"), Page: lombardia + "d/bmxa-nmtm", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id_area"), Capacity: r.int("stalli"),
				Address: address(join(" ", r.str("toponimo"), r.str("indirizzo")), r.str("civico"))}, r, "longitude", "latitude")
		})},

	// Motorcycles.
	{Key: "bergamo-moto", Title: "Posti per Moto", Town: "Bergamo", Publisher: "Comune di Bergamo", Kind: Motorcycle,
		URL: socrata("xp57-9ch7"), Page: lombardia + "d/xp57-9ch7", Licence: iodl, parse: stalls("sigla", "M", 1.5)},

	// Ticket machines.
	{Key: "roma-parcometri", Title: "Parcometri", Town: "Roma", Publisher: "Roma Capitale", Kind: Meter,
		URL: roma + "api/3/action/package_show?id=b32b19b1-26a4-47e8-98f7-75dcf3ab733b", latest: newestCSV,
		Page: roma + "dataset/b32b19b1-26a4-47e8-98f7-75dcf3ab733b", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("codice"), Name: r.str("codice"), Address: join(", ", r.str("indirizzo"), r.str("ubicazione")),
				Facts: r.facts("tariffa", "Tariffa", "ambito", "Zona")}, r, "longitude", "latitude")
		})},
	{Key: "brescia-parcometri", Title: "Parcometri", Town: "Brescia", Publisher: "Brescia Mobilità", Kind: Meter,
		URL: brescia + "Parcometri%20-%20Brescia.csv", Page: "https://github.com/BresciaMobilita/Open-Data", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("numero parcometro"), Name: r.str("numero parcometro"), Address: r.str("nome parcometro")}, r, "longitudine", "latitudine")
		})},
}

func socrata(id string) string { return lombardia + "resource/" + id + ".json?$limit=50000" }

func fee(free bool) [2]string {
	if free {
		return [2]string{"Tariffa", "gratuito"}
	}
	return [2]string{"Tariffa", "a pagamento"}
}

// afterDash is the text of "1 - buono".
func afterDash(s string) string {
	_, text, ok := strings.Cut(s, " - ")
	if !ok {
		return s
	}
	return text
}

// once keeps the first row of each name: Rho repeats a parking for every timetable.
func once(parse func([]byte) ([]Place, error)) func([]byte) ([]Place, error) {
	return func(b []byte) ([]Place, error) {
		all, err := parse(b)
		out, seen := all[:0], map[string]bool{}
		for _, p := range all {
			if !seen[p.Name] {
				seen[p.Name] = true
				out = append(out, p)
			}
		}
		return out, err
	}
}

// newestCSV finds the last CSV of a CKAN dataset that adds a file, with the
// date in front of its name, at every update.
func newestCSV(b []byte) (string, error) {
	var d struct {
		Result struct {
			Resources []struct{ Name, Format, URL string }
		}
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return "", err
	}
	var name, url string
	for _, r := range d.Result.Resources {
		if strings.EqualFold(r.Format, "csv") && cmp.Compare(r.Name, name) > 0 && strings.HasPrefix(r.URL, roma) {
			name, url = r.Name, r.URL
		}
	}
	if url == "" {
		return "", errors.New("no CSV file in the dataset")
	}
	return url, nil
}

// address puts together street and number. Numbers are often 0 when missing.
func address(street, number string) string {
	if name, kind, ok := strings.Cut(strings.TrimSuffix(street, ")"), " ("); ok && kind != strings.ToLower(kind) { // "Borgo di S.Pietro (Via)"
		street = kind + " " + name
	}
	if _, name, _ := strings.Cut(street, " "); name == strings.ToUpper(name) { // "VIA BORGARO", "Via BORGARO"
		street = title(street)
	}
	street = capital(street)
	if number = strings.ToLower(number); number == "0" || number == "nd" || street == "" {
		number = ""
	}
	return join(", ", street, number)
}

// Words that stay lower case inside an address or a name.
var small = map[string]bool{"a": true, "ad": true, "al": true, "alla": true, "alle": true, "ai": true, "con": true, "da": true, "dal": true,
	"dalla": true, "d'": true, "de": true, "dei": true, "degli": true, "del": true, "della": true, "delle": true, "dello": true, "di": true,
	"e": true, "in": true, "per": true}

// title writes "VIA DELLE AMARENE" as "Via delle Amarene".
func title(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if i == 0 || !small[w] {
			words[i] = capital(w)
		}
	}
	return strings.Join(words, " ")
}

// capital makes the first letter upper case, and those after an apostrophe, a
// dot or a slash.
func capital(s string) string {
	out, up := []rune(s), true
	for i, r := range out {
		if up {
			out[i] = []rune(strings.ToUpper(string(r)))[0]
		}
		up = r == '\'' || r == '.' || r == '/' || r == '-'
	}
	return string(out)
}

func init() {
	seen := map[string]bool{}
	for _, s := range Sources {
		if seen[s.Key] {
			panic(fmt.Sprintf("dataset %s is listed twice", s.Key))
		}
		seen[s.Key] = true
	}
}
