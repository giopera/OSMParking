package opendata

import (
	"cmp"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	bologna   = "https://opendata.comune.bologna.it/"
	lombardia = "https://www.dati.lombardia.it/"
	trento    = "https://gis.comune.trento.it/dbexport?db=base&sc=mobilita&fr=geojson&ly="
	trentino  = "https://dati.trentino.it/dataset/"
	milano    = "https://dati.comune.milano.it/dataset/"
	brescia   = "https://raw.githubusercontent.com/BresciaMobilita/Open-Data/refs/heads/main/Sosta/"
	national  = "https://www.dati.gov.it/view-dataset/dataset?id="
	ferrara   = "https://sit.comune.fe.it/geoserverckan/Ferrara/"
	veneto    = "https://dati.veneto.it/"
	google    = "https://docs.google.com/spreadsheets/d/e/"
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
		File: "torino-rastrelliere.csv", Page: national + "d3a225a6-83bb-429e-affd-2f3340843504", Licence: ccby, SRID: 3003, AsOf: "2018",
		parse: table(func(r row) (Place, bool) {
			return at(Place{Address: address(r.str("via"), r.str("civico")), Facts: r.facts("archi", "Archi")}, r, "x", "y")
		})},
	{Key: "ferrara-rastrelliere", Title: "Rastrelliere Portabici", Town: "Ferrara", Publisher: "Comune di Ferrara", Kind: Bicycle,
		URL: wfs("Rastrelliere_portabici_preview", "Ferrara"), Page: "https://dati.comune.fe.it/dataset/rastrelliere-portabici", Licence: ccby, SRID: 25832,
		parse: geoJSON(func(r row) (Place, bool) {
			r["stato"] = strings.ToLower(r.str("STATO"))
			if r.str("PUBBLICO") == "NO" {
				r["uso"] = "privato"
			}
			return Place{Capacity: r.int("NUMERO_STA"), Address: address(r.str("VIA"), ""),
				Facts: r.facts("NOTE", "Dove", "uso", "Uso", "stato", "Stato")}, true
		})},
	{Key: "vicenza-rastrelliere", Title: "Rastrelliere per Biciclette", Town: "Vicenza", Publisher: "Comune di Vicenza", Kind: Bicycle,
		URL:  veneto + "sites/default/files/metadata_updfile/Rastrelliere.zip", // the CSV has no positions
		Page: veneto + "opendata/Rastrelliere_per_il_parcheggio_delle_biciclette_nel_territorio_comunale_di_Vicenza", Licence: ccby,
		parse: shapefile(func(r row) (Place, bool) {
			return Place{Ref: r.str("gid"), Capacity: r.int("n_posti"),
				Facts: r.facts("collocazio", "Dove", "orientamen", "Disposizione", "stato_cons", "Stato")}, true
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
	{Key: "torino-parcheggi", Title: "Parcheggi in Struttura", Town: "Torino", Publisher: "5T", Kind: Car, Partial: true,
		URL: "https://opendata.5t.torino.it/get_pk", Page: national + "332df098-907c-4468-bf07-d2d01cfe591b", Licence: iodl, parse: garages},
	{Key: "ferrara-parcheggi", Title: "Parcheggi Pubblici", Town: "Ferrara", Publisher: "Comune di Ferrara", Kind: Car, Partial: true,
		URL: wfs("2h_Parcheggi_pubblici_preview", "Ferrara"), Page: "https://dati.comune.fe.it/dataset/2h-parcheggi-pubblici", Licence: ccby, SRID: 3003,
		parse: geoJSON(func(r row) (Place, bool) {
			name := capital(strings.ReplaceAll(r.str("DESCRIZION"), "_", " "))
			bicycles := strings.Contains(name, "biciclette")
			if name == "Parcheggio" {
				name = ""
			}
			p := Place{Name: name, Address: join(", ", address(r.str("INDIRIZZO"), ""), r.str("LOCALITA"))}
			if r.str("SOTTOTIPO") == "INTERSCAMBIO" { // the others are markets
				p.Facts = [][2]string{{"Tipo", "interscambio"}}
			}
			return p, !bicycles
		})},
	{Key: "prato-parcheggi", Title: "Aree di Parcheggio", Town: "Prato", Publisher: "Comune di Prato", Kind: Car, Partial: true,
		URL:  "https://odn.comune.prato.it/dataset/eed97a92-21bf-4411-aa51-bb796be3b278/resource/3f251722-95e7-4b6e-99d3-f6d2b03befe5/download/piazzalieareediparcheggio.zip",
		Page: national + "4e54e58b-2ad3-4542-830f-816f58580ea1", Licence: ccby,
		parse: shapefile(pratoParking)},
	{Key: "matera-parcheggi", Title: "Parcheggi e Posti Auto", Town: "Matera", Publisher: "Comune di Matera", Kind: Car, Partial: true, AsOf: "2018",
		URL:  google + "2PACX-1vQx6xLrbSZIrZx0p3n7Tjy3nnkxp_gVRRMW8s8KZilYs3Qkz-LwHXYWjpCaoQApjQSfOxpn6hhqaMbn/pub?output=csv",
		Page: national + "1121b358-3131-4dda-915e-ca24ad6142d6", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			r["tipologia"] = strings.ToLower(r.str("tipologia"))
			return at(Place{Name: title(r.str("denominazione")), Capacity: r.int("posti al coperto") + r.int("posti in superficie"),
				Address: address(r.str("ubicazione"), ""), Facts: r.facts("tipologia", "Tipo", "posti per disabili", "Posti per disabili")}, r, "lon", "lat",
				!strings.Contains(strings.ToUpper(r.str("denominazione")), "CAMPER"))
		})},
	{Key: "emilia-romagna-sentieri", Title: "Parcheggi Vicino ai Sentieri", Town: "Emilia-Romagna", Publisher: "Regione Emilia-Romagna", Kind: Car, Partial: true,
		URL: "https://servizigis.regione.emilia-romagna.it/wfs/rete_escursionistica?service=WFS&version=2.0.0&request=GetFeature" +
			"&typeNames=portale_rete_escursionistica:Parcheggio&srsName=urn:ogc:def:crs:EPSG::4326&outputFormat=GEOJSON",
		Page: national + "ad475ddf-7042-4c32-ac94-bb9b3aa9b4f6", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) { return Place{Ref: r.str("ID_POI")}, true })},
	{Key: "cremona-posti-auto", Title: "Posti Auto Liberi", Town: "Cremona", Publisher: "Comune di Cremona", Kind: Car, Partial: true,
		URL: socrata("xywh-ie8f"), Page: lombardia + "d/xywh-ie8f", Licence: ccby, parse: stalls("tipo_area", 1.5, 5, "L")},
	{Key: "bergamo-posti-auto", Title: "Posti Auto", Town: "Bergamo", Publisher: "Comune di Bergamo", Kind: Car, Partial: true, // free, for some time, paid
		URL: socrata("xp57-9ch7"), Page: lombardia + "d/xp57-9ch7", Licence: iodl, parse: stalls("sigla", 1.5, 5, "L", "T", "P")},
	{Key: "lecco-parcheggi-rosa", Title: "Parcheggi Rosa", Town: "Lecco", Publisher: "Comune di Lecco", Kind: Car, Partial: true,
		URL: socrata("a6wg-fjc3"), Page: lombardia + "d/a6wg-fjc3", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			p := Place{Facts: r.facts("n_stalli", "Posti rosa")}
			p.X, p.Y = centre(r.geometry("the_geom").vertices())
			return p, true
		})},
	{Key: "berlingo-parcheggi", Title: "Parcheggi", Town: "Berlingo", Publisher: "Comune di Berlingo", Kind: Car, Partial: true,
		URL: socrata("6tz3-p597"), Page: lombardia + "d/6tz3-p597", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Address: location(r.str("ubicazione")), Facts: [][2]string{fee(r.str("gratuito") == "SI")}}, r, "longitude", "latitude")
		})},
	{Key: "toscolano-maderno-parcheggi", Title: "Parcheggi", Town: "Toscolano Maderno", Publisher: "Comune di Toscolano Maderno", Kind: Car, Partial: true,
		URL: socrata("77uk-wzgp"), Page: lombardia + "d/77uk-wzgp", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id_parcheggio"), Address: location(r.str("ubicazione"))}, r, "latitude", "longitude", // the other way round in the list
				r.float("longitude") > 45.5) // one is 30 km south of the town
		})},
	{Key: "roma-interscambio", Title: "Parcheggi di Interscambio", Town: "Roma", Publisher: "Roma Capitale", Kind: Car, Partial: true,
		URL: roma + "api/3/action/package_show?id=baee58ee-d3b5-4d40-a5b2-87f5875ef167", latest: newestCSV,
		Page: roma + "dataset/baee58ee-d3b5-4d40-a5b2-87f5875ef167", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			p := Place{Name: title(r.str("nome")), Capacity: r.int("p_totali"), Address: r.str("indirizzo"), Facts: r.facts("tpl", "Trasporti", "tariffa", "Tariffa", "orario", "Orario")}
			if n := r.int("p_disabili"); n > 0 {
				p.Facts = append(p.Facts, [2]string{"Posti per disabili", fmt.Sprint(n)})
			}
			return at(p, r, "longitude", "latitude")
		})},
	{Key: "torino-abbonamento", Title: "Parcheggi in Abbonamento", Town: "Torino", Publisher: "Comune di Torino", Kind: Car, Partial: true, AsOf: "2016",
		URL: "http://geoportale.comune.torino.it/geodati/zip/parcheggi_accesso_controllato_geo.zip", Page: national + "3584e21b-bc98-42d5-98f4-41ca7d500995", Licence: ccby, SRID: 3003,
		parse: shapefile(func(r row) (Place, bool) { // the others are in torino-parcheggi
			return Place{Ref: r.str("id_parcheg"), Name: title(r.str("denominazi")), Address: capital(r.str("ubicazione"))}, strings.HasPrefix(r.str("tipologia"), "AFFITTO")
		})},
	{Key: "faentina-parcheggi", Title: "Parcheggi Pubblici", Town: "Romagna Faentina", Publisher: "Unione della Romagna Faentina", Kind: Car, Partial: true,
		URL: "https://apps.romagnafaentina.it/geoserver-next/Unione_Romagna_Faentina_public/parcheggi_pubblici_preview/wfs?service=WFS&version=1.3.0" +
			"&request=GetFeature&typename=Unione_Romagna_Faentina_public:parcheggi_pubblici_preview&outputformat=application/json",
		Page: national + "bbe1cbf4-cce8-4d60-abb5-97a3b42dc861", Licence: ccby, SRID: 3003,
		parse: geoJSON(func(r row) (Place, bool) {
			town := map[string]string{"039004": "Brisighella", "039005": "Casola Valsenio", "039006": "Castel Bolognese", "039010": "Faenza", "039015": "Riolo Terme", "039018": "Solarolo"}
			return Place{Ref: r.str("id"), Address: town[r.str("COD_ISTAT")]}, true
		})},
	{Key: "reggio-emilia-parcheggi", Title: "Parcheggi del Piano Sosta", Town: "Reggio Emilia", Publisher: "Comune di Reggio Emilia", Kind: Car, Partial: true, AsOf: "2014",
		URL: "https://opendata.comune.re.it/dataset/d4e04de5-4d5c-4a85-bbce-8ed9d1e52f87/resource/f55e7b06-5577-448c-b86b-9671108672fc/download/pianososta.zip", Page: national + "92030be7-2f25-467d-8fdd-67631fcda142", Licence: public, SRID: 3003,
		parse: shapefile(func(r row) (Place, bool) { // the others are zones of many streets
			name := strings.ToUpper(r.str("localizz"))
			return Place{Name: title(name), Capacity: r.int("stalli"), Facts: r.facts("tipolo", "Tipo")},
				strings.HasPrefix(name, "PARCHEGGIO ") || strings.HasPrefix(name, "PARK ")
		})},
	{Key: "genova-interscambio", Title: "Parcheggi di Interscambio", Town: "Genova", Publisher: "Comune di Genova", Kind: Car, Partial: true,
		URL: "https://mappe.comune.genova.it/geoserver/SITGEO/wfs?service=WFS&version=2.0.0&request=GetFeature" +
			"&typeNames=SITGEO:V_MOB_PARKS_INTERSCAMBIO&outputFormat=application/json&srsName=EPSG:4326",
		Page: "https://geodati.gov.it/geoportal-catalog/rest/metadata/item/c_d969%3A2650be84-5f7b-4af1-9fe6-d9d3db477a7e/html", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Ref: r.str("ID"), Name: title(r.str("NOME")), Capacity: r.int("NUMERO_STALLI")}, true
		})},
	{Key: "arezzo-scambiatori", Title: "Parcheggi Scambiatori", Town: "Arezzo", Publisher: "Comune di Arezzo", Kind: Car, Partial: true,
		URL:  "https://sit.comune.arezzo.it/metarepo2/api/datasets/nodi_strategici/resources/340/GeoJSON",
		Page: national + "52200ec7-eab5-442f-a558-728055ea25a7", Licence: ccby, SRID: 3003,
		parse: geoJSON(func(r row) (Place, bool) { return Place{}, r.str("descr") == "Parcheggi scambiatori" })},
	{Key: "lecce-interscambio", Title: "Parcheggi di Interscambio", Town: "Lecce", Publisher: "Comune di Lecce", Kind: Car, Partial: true, AsOf: "2015",
		URL:  "https://dati.comune.lecce.it/dataset/6f85e6f1-388e-4103-b899-de226340ccd3/resource/6b08de68-63c9-4113-a728-1de7adc3d083/download/pianosostadellacittadilecce.geojson",
		Page: national + "a12e44e2-8d44-4da3-a784-6cc146f3f448", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) { // the others are zones of many streets
			_, name, ok := strings.Cut(r.str("name"), " - ")
			return Place{Name: title(name)}, ok && strings.HasPrefix(r.str("description"), "PARCHEGGIO INTERSCAMBIO")
		})},
	{Key: "rimini-parcheggi", Title: "Parcheggi Raggiungibili", Town: "Rimini", Publisher: "Comune di Rimini", Kind: Car, Partial: true,
		URL:  "https://services3.arcgis.com/fk8H6ZIXghEo5UZA/arcgis/rest/services/parcheggi_raggiungibili/FeatureServer/0/query?where=1%3D1&outFields=*&f=geojson&outSR=4326",
		Page: national + "31b5c331-b0fa-46f0-b086-43574d107595", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) { return Place{Ref: r.str("FID"), Name: r.str("nome")}, true })},
	// Towns around Vicenza, on the portal of Regione Veneto.
	townParkings("valdagno", "Valdagno", "Comune-di-Valdagno---Parcheggi", "4391f986-d94c-47f2-919b-86febdc3a1ca"),
	townParkings("malo", "Malo", "Comune-di-Malo---Parcheggi", "0cea703a-f55c-4c36-b8ca-3608f21be1d0"),
	townParkings("monte-di-malo", "Monte di Malo", "Comune-di-Monte-di-Malo---Parcheggi", "487dceca-0241-4a46-9302-dd1e9402793b"),
	townParkings("schio", "Schio", "Comune-di-Schio---Parcheggi", "2bdb2555-2a24-49a0-af1d-a6eff9236f00"),
	townParkings("isola-vicentina", "Isola Vicentina", "Comune-di-Isola-Vicentina---Parcheggi", "e4d0342e-1cb1-40cf-a7c5-4c9aa441122e"),
	townParkings("bassano", "Bassano del Grappa", "Parcheggi-nel-comune-di-Bassano-del-Grappa", "aa8e849e-d226-4e3a-bbd1-10ee8062183f"),
	townParkings("marostica", "Marostica", "Parcheggi-nel-Comune-di-Marostica", "647273c0-e8a0-48b4-98c5-970752e78f47"),
	townParkings("mussolente", "Mussolente", "Parcheggi-nel-Comune-di-Mussolente", "5001be1c-cda4-4d01-bb7e-7b99d4a319ec"),
	townParkings("pove", "Pove del Grappa", "Parcheggi-nel-Comune-di-Pove-del-Grappa", "acdc7b65-06f8-49a9-b629-f790fd9a591d"),
	townParkings("pianezze", "Pianezze", "Parcheggi-nel-Comune-di-Pianezze", "ad2de4fc-37ec-41bb-88b6-142df4727419"),
	townParkings("cartigliano", "Cartigliano", "Parcheggi-nel-comune-di-Cartigliano", "b5b17005-7f36-47e7-b363-d66422853cf9"),
	townParkings("colceresa", "Colceresa", "Parcheggi-pubblici-del-Comune-di-Colceresa", "652ee993-c3dc-42d2-a385-b7a608343f72"),
	townParkings("tezze", "Tezze sul Brenta", "Parcheggi-di-Tezze-sul-Brenta", "99b27de1-a853-4c3f-b6d5-e6b5663255e7"),

	// Spaces for disabled people.
	{Key: "bologna-disabili", Title: "Posti per Disabili", Town: "Bologna", Publisher: "Comune di Bologna", Kind: Disabled,
		URL:  bologna + "api/v2/catalog/datasets/sosta-veicoli-a-servizio-di-persone-disabili-h/exports/geojson",
		Page: bologna + "explore/dataset/sosta-veicoli-a-servizio-di-persone-disabili-h/information/", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			r["disposti"] = capital(strings.ToLower(r.str("disposti")))
			return Place{Capacity: r.int("numero"), Address: address(title(r.str("via")), r.str("civico")), Facts: r.facts("disposti", "Disposizione")}, true
		})},
	{Key: "torino-disabili", Title: "Posti per Disabili", Town: "Torino", Publisher: "Comune di Torino", Kind: Disabled,
		File: "torino-disabili.csv", Page: national + "d4322ee8-574a-4f6c-bbcc-38bcefaec669", Licence: ccby, SRID: 3003, AsOf: "maggio 2019",
		parse: table(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id"), Capacity: r.int("posti"), Address: address(r.str("via"), r.str("civico"))}, r, "x", "y")
		})},
	{Key: "bergamo-disabili", Title: "Posti per Disabili", Town: "Bergamo", Publisher: "Comune di Bergamo", Kind: Disabled,
		URL: socrata("xp57-9ch7"), Page: lombardia + "d/xp57-9ch7", Licence: iodl, parse: stalls("sigla", 1.5, 1, "H")},
	{Key: "livorno-disabili", Title: "Posti per Disabili", Town: "Livorno", Publisher: "Comune di Livorno", Kind: Disabled,
		URL:  "https://livornosit.ldpgis.it/metarepo2/api/datasets/parcheggi_riservati_disabili/download",
		Page: national + "727a7ba2-f043-47ca-b6f0-8576a19539c6", Licence: ccby, SRID: 3003,
		parse: geoJSON(func(r row) (Place, bool) {
			return Place{Address: address(r.str("indirizzo"), r.str("civ. rif."))}, true
		})},
	{Key: "cesena-disabili", Title: "Posti per Disabili", Town: "Cesena", Publisher: "Comune di Cesena", Kind: Disabled,
		URL:  "https://servizisit.unionevallesavio.it/geonextservices/gnsvcopendata/csv/1/OD_SOSTA_DISABILI_SDO",
		Page: national + "4328efcd-5621-4d07-9184-f8f3daabb379", Licence: ccby, SRID: 25832,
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
	{Key: "verona-disabili", Title: "Posti per Disabili", Town: "Verona", Publisher: "Comune di Verona", Kind: Disabled,
		URL: veneto + "export/csv/Comune-di-Verona---Sosta-Riservata-Invalidi.csv", Page: national + "c96b360d-1118-4daa-9022-063b336c768d", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			note := strings.ToLower(r.str("note_aggiu"))
			return at(Place{Ref: r.str("id_stallo"), Capacity: 1}, r, "longitudine", "latitudine",
				!strings.Contains(note, "revocat") && !strings.Contains(note, "abrogat") && !strings.Contains(note, "personalizzato"))
		})},
	{Key: "modena-disabili", Title: "Posti per Disabili", Town: "Modena", Publisher: "Comune di Modena", Kind: Disabled, AsOf: "2024",
		URL: "https://geonext.comune.modena.it/geoservernext/Modena/Parcheggi_disabili_-_visualizzazione_open_data_preview/wfs?service=WFS&version=1.3.0" +
			"&request=GetFeature&typename=Modena_public:Parcheggi_disabili_-_visualizzazione_open_data_preview&outputformat=csv",
		Page: national + "43391cac-f4b7-4687-9170-da6379eb52b9", Licence: ccby, SRID: 3003,
		parse: table(func(r row) (Place, bool) {
			p := Place{Ref: r.str("gid"), Capacity: 1, Address: address(r.str("nome_via"), r.str("civico")+strings.ToLower(r.str("esponente")))}
			_, err := fmt.Sscanf(r.str("shape"), "POINT (%g %g)", &p.X, &p.Y)
			return p, err == nil // the unknown ones are at 1 1, which is not plausible
		})},
	{Key: "ferrara-disabili", Title: "Posti per Disabili", Town: "Ferrara", Publisher: "Comune di Ferrara", Kind: Disabled,
		URL:  wfs("Aree_di_sosta_disabili_generiche_attive_preview", "Ferrara_public"),
		Page: "https://dati.comune.fe.it/dataset/aree-di-sosta-disabili-generiche-attive", Licence: ccby, SRID: 3003,
		parse: geoJSON(func(r row) (Place, bool) {
			p := Place{Ref: r.str("gid"), Address: address(r.str("via"), r.str("num")+strings.ToLower(r.str("esp"))), Facts: [][2]string{}}
			if layout := map[string]string{"P": "a pettine", "L": "in linea", "S": "a spina"}[strings.TrimSuffix(r.str("disp"), " doppia")]; layout != "" {
				p.Facts = append(p.Facts, [2]string{"Disposizione", layout})
			}
			return p, true
		})},
	{Key: "lecce-disabili", Title: "Posti per Disabili", Town: "Lecce", Publisher: "Comune di Lecce", Kind: Disabled, AsOf: "2016",
		// The sheet behind the short link of the catalogue, without its columns of internal notes.
		URL:  "https://docs.google.com/spreadsheets/d/1m9pMNpSDgdzw1X_Yw7uO9Pm7zhMUhz9hZb0a1hcjq4s/gviz/tq?gid=0&tqx=out:csv&tq=select+A,B,C+where+B+is+not+null+and+not+D+contains+'eliminata'",
		Page: national + "e6c50e99-4263-4b41-b0e9-1935f4b66534", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			return at(Place{Address: index(r.str("name"))}, r, "longitude", "latitude")
		})},
	{Key: "berlingo-disabili", Title: "Posti per Disabili", Town: "Berlingo", Publisher: "Comune di Berlingo", Kind: Disabled,
		URL: socrata("k548-qax4"), Page: lombardia + "d/k548-qax4", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id_area"), Capacity: r.int("stalli"), Address: location(r.str("ubicazione"))}, r, "longitude", "latitude")
		})},
	{Key: "ranzanico-disabili", Title: "Posti per Disabili", Town: "Ranzanico", Publisher: "Comune di Ranzanico", Kind: Disabled,
		URL: socrata("dccx-a8k2"), Page: lombardia + "d/dccx-a8k2", Licence: cc0,
		parse: records(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("id_area"), Capacity: r.int("stalli"), Address: location(r.str("ubicazione"))}, r, "longitude", "latitude")
		})},

	// Motorcycles.
	{Key: "bergamo-moto", Title: "Posti per Moto", Town: "Bergamo", Publisher: "Comune di Bergamo", Kind: Motorcycle,
		URL: socrata("xp57-9ch7"), Page: lombardia + "d/xp57-9ch7", Licence: iodl, parse: stalls("sigla", 1.5, 1, "M")},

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
	{Key: "lecce-parcometri", Title: "Parcometri", Town: "Lecce", Publisher: "Comune di Lecce", Kind: Meter, AsOf: "2017",
		URL:  "https://dati.comune.lecce.it/dataset/e147ab0a-e111-4f4f-bbb6-e23e64b4160d/resource/3fb8ceed-5d82-4672-820e-8f4855d40da3/download/parcometricittdilecce1.geojson",
		Page: national + "0eebc66b-ff65-409e-a532-ca313d3b36e2", Licence: ccby,
		parse: geoJSON(func(r row) (Place, bool) {
			r["Zona"] = strings.TrimPrefix(r.str("Zona"), "Zona ")
			return Place{Ref: r.str("Parcometro"), Name: r.str("Parcometro"), Address: join(", ", join(" ", r.str("Toponimo"), r.str("Indirizzo")), r.str("note")),
				Facts: r.facts("Tariffa (€/h)", "Tariffa oraria", "Zona", "Zona")}, true
		})},
	{Key: "trani-parcometri", Title: "Parcometri", Town: "Trani", Publisher: "Comune di Trani", Kind: Meter,
		URL:  "https://dati.puglia.it/ckan/dataset/09e03439-c65a-4247-8abe-ed076f6aa651/resource/81757e5d-09f5-4430-86bf-769f5564d943/download/parcometri_trani.csv",
		Page: "https://dati.puglia.it/ckan/dataset/09e03439-c65a-4247-8abe-ed076f6aa651", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("matricola"), Name: r.str("matricola"), Address: address(r.str("toponimo"), r.str("civico"))}, r, "longitudine", "latitudine")
		})},
	{Key: "martina-franca-parcometri", Title: "Parcometri", Town: "Martina Franca", Publisher: "Comune di Martina Franca", Kind: Meter, AsOf: "2019",
		URL:  google + "2PACX-1vS5ii-fNkcq816_rrMcg822u7D5Oceh-ITNGdq2AuJCcJ3nTEJWq3CszK2A7yvuCe0p4I4LhbNcqZMk/pub?gid=0&single=true&output=csv",
		Page: national + "25ab8aaf-cf18-4a79-9cfe-788db9749fa2", Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			return at(Place{Ref: r.str("n"), Address: address(r.str("ubicazione"), r.str("civico")), Facts: r.facts("settore", "Settore")}, r, "lon", "lat")
		})},
}

// pratoParking leaves out the squares where cars happen to park and the private
// parkings, which are in the same list.
func pratoParking(r row) (Place, bool) {
	where, ok := strings.CutPrefix(r.str("topo_int"), "Area di parcheggio ")
	where, private := strings.CutPrefix(where, "privata ")
	where, open := strings.CutPrefix(where, "uso pubblico ")
	name := r.str("note")
	if !strings.HasPrefix(name, "Parcheggio ") || strings.HasPrefix(name, "Parcheggio privato") {
		name = ""
	}
	return Place{Name: name, Address: capital(strings.TrimPrefix(where, "su "))}, ok && (!private || open) && r.str("tipo") != "p_c"
}

// wfs is a layer of the map server of Ferrara.
func wfs(layer, space string) string {
	return ferrara + layer + "/wfs?service=WFS&version=1.3.0&request=GetFeature&outputFormat=application/json&typeName=" + space + ":" + layer
}

// townParkings are the car parks of a town of the province of Vicenza: they all
// use one of two tables.
func townParkings(key, town, file, page string) Source {
	return Source{Key: key + "-parcheggi", Title: "Parcheggi", Town: town, Publisher: "Comune di " + town, Kind: Car, Partial: true, AsOf: "2022",
		URL: veneto + "export/csv/" + file + ".csv", Page: national + page, Licence: ccby,
		parse: table(func(r row) (Place, bool) {
			name := join("", r.str("nome_struttura"), r.str("titolo"), r.str("nome"))
			if before, after, ok := strings.Cut(name, " - "); ok && strings.HasPrefix(strings.ToLower(town), strings.ToLower(before)) { // "Pove - Piazzale degli alpini"
				name = capital(after)
			}
			return at(Place{Ref: r.str("id"), Name: name, Address: address(r.str("indirizzo"), r.str("civico")),
				Capacity: max(r.int("posti_totale"), r.int("posti_totali"), r.int("numero_posti")),
				Facts: append(positive(r, "posti_a_pagamento", "A pagamento", "posti_con_disco_orario", "Con disco orario", "posti_liberi", "Liberi", "posti_disabili", "Per disabili"),
					r.facts("note", "Note")...)}, r, "longitudine", "latitudine")
		})}
}

// positive are the facts that are numbers above 0.
func positive(r row, pairs ...string) [][2]string {
	out := [][2]string{}
	for _, f := range r.facts(pairs...) {
		if f[1] != "0" {
			out = append(out, f)
		}
	}
	return out
}

// garages reads the list of Turin, which also has the free spaces of the moment.
func garages(b []byte) ([]Place, error) {
	var d struct {
		List []struct {
			ID    string  `xml:"ID,attr"`
			Name  string  `xml:",attr"`
			Total int     `xml:",attr"`
			Lat   float64 `xml:"lat,attr"`
			Lon   float64 `xml:"lng,attr"`
		} `xml:"PK_data"`
	}
	if err := xml.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	var out []Place
	for _, g := range d.List {
		if !strings.Contains(g.Name, "CAMPER") {
			out = append(out, Place{Ref: g.ID, X: g.Lon, Y: g.Lat, Name: title(g.Name), Capacity: g.Total})
		}
	}
	return out, nil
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

// location is the address in the single column of some towns of Lombardy:
// "BS,Berlingo,A799,Via,Roma,12,25030" or "Comune:RANZANICO, Indirizzo:VIA ROMA, Civico:1, ...".
func location(s string) string {
	parts := strings.Split(s, ",")
	if len(parts) < 6 {
		return capital(s)
	}
	if street, ok := strings.CutPrefix(strings.TrimSpace(parts[1]), "Indirizzo:"); ok {
		return address(street, digits(strings.TrimPrefix(strings.TrimSpace(parts[2]), "Civico:")))
	}
	return address(strings.TrimSpace(parts[3])+" "+strings.TrimSpace(parts[4]), digits(strings.TrimSpace(parts[5])))
}

// digits leaves out what is not a house number: "/", "dato di prossimo caricamento".
func digits(s string) string {
	if s == "" || s[0] < '0' || s[0] > '9' {
		return ""
	}
	return s
}

var indexed = regexp.MustCompile(`^([^,]+),\s*(.*?)[,\s]*\b(VIA|VIALE|PIAZZA|PIAZZALE|PIAZZETTA|CORSO|LARGO|VICO|VICOLO)\b[,\s]*(.*)$`)

// index puts an address of an alphabetical list, "ARGENTO, G. VIA 14", in order.
func index(s string) string {
	m := indexed.FindStringSubmatch(s)
	if m == nil {
		return title(s)
	}
	street := title(join(" ", m[3], m[2], m[1]))
	if strings.HasPrefix(m[4], "(") { // "ABRUZZI, VIA (Parcheggi scuola Ammirato)"
		return street + " " + m[4]
	}
	return join(", ", street, title(m[4]))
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
