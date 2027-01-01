/* Parcheggi per auto, biciclette e moto di OpenStreetMap in Italia: capienza, singoli
   posti, parcometri, ingressi e possibili problemi di mappatura. La scheda "Dati Aperti"
   è in opendata.js, ciò che le due hanno in comune in map.js.
   Plain JS + MapLibre, nessun passaggio di build. */
(function () {
  "use strict";

  const { esc, num, HOVER, flash } = UI; // interfaccia comune (ui.js)
  const { PCT, glyph, sumOf } = ParkingMap;

  const cfg = window.PARKING_CONFIG;
  const params = new URLSearchParams(location.search);
  const API = (params.get("api") || cfg.apiUrl).replace(/\/$/, "");

  // Ogni oggetto ha un veicolo, un tipo (quanto è completa la capienza), zero o
  // più categorie di posti riservati e zero o più problemi.
  // [chiave, disegno, etichetta, descrizione]
  const VEHICLES = [
    ["car", '<path d="M8.5 20V4.5h5a4.4 4.4 0 0 1 0 8.8h-5" stroke-width="3"/>', "Auto", "Parcheggi per auto (amenity=parking)"],
    ["bicycle", '<circle cx="5.5" cy="16.5" r="3.8"/><circle cx="18.5" cy="16.5" r="3.8"/><path d="M5.5 16.5 9 9h6.5l3 7.5M9 9l3.5 7.5L15.5 9M7.5 8h3M15.5 9l-.8-3h2.6"/>', "Biciclette", "Rastrelliere e depositi per biciclette (amenity=bicycle_parking)"],
    ["motorcycle", '<circle cx="5" cy="16.5" r="3.5"/><circle cx="19" cy="16.5" r="3.5"/><path d="M5 16.5 8.5 12H15l4 4.5L15.5 7H13M8.5 12 6 9.5h4.5l2 2.5M8.5 16.5h5L15 12"/>', "Moto", "Parcheggi per moto e scooter (amenity=motorcycle_parking)"],
    ["scooter", '<circle cx="5.5" cy="18" r="2.2"/><circle cx="18.5" cy="18" r="2.2"/><path d="M7.7 18h6.5a4 4 0 0 1 2.6-3.8L14.5 4.5H11"/>', "Monopattini", "Aree per monopattini e piccoli veicoli elettrici"],
  ];
  // [chiave, colore, etichetta, descrizione]
  const KINDS = [
    ["capacity", "#2563eb", "Capienza Indicata", "Parcheggi con il numero totale di posti (capacity). Il simbolo è più grande se i posti sono di più"],
    ["partial", "#475569", "Capienza Parziale", "Parcheggi con capacity:* solo per alcune categorie, senza il totale"],
    ["none", "#a3aebd", "Senza Capienza", "Parcheggi senza alcuna informazione sui posti"],
  ];
  // Negli aggregati non contano i singoli posti, ma i parcheggi che ne hanno.
  const SPACES = ["space", "#7c3aed", "Con Posti Disegnati", "Parcheggi con i singoli posti disegnati al loro interno (amenity=parking_space). Da vicino i posti sono aree colorate: viola, o del colore della categoria a cui sono riservati"];
  // Ciò che serve a un parcheggio, in un quadrato: [chiave, disegno, etichetta, descrizione, nome di uno solo]
  const EQUIPMENT_COLOR = "#0f766e";
  const EQUIPMENT = [
    ["payment", '<path d="M8 3.500h8A1.500 1.500 0 0 1 17.500 5v8a1.500 1.500 0 0 1-1.500 1.500H8A1.500 1.500 0 0 1 6.500 13V5A1.500 1.500 0 0 1 8 3.500zM12 14.500V21M9 21h6M9.500 7.200h5M9.500 10.600h5"/>', "Parcometri e Casse", "Parcometri (vending=parking_tickets), e casse e validatrici accanto a un parcheggio", "Parcometro"],
    ["entrance", '<path d="M3.500 20V10L12 4l8.500 6v10M12 10v8M8.800 14.800 12 18l3.200-3.200"/>', "Ingressi", "Ingressi di parcheggi interrati e multipiano (amenity=parking_entrance)", "Ingresso di un parcheggio"],
    ["gate", '<path d="M6 21V8M3 21h6M6 12.500 21.500 7M3.500 8h5"/>', "Sbarre e Limitatori", "Sbarre, caselli e limitatori di altezza accanto a un parcheggio", "Sbarra"],
    ["charging", '<path d="M13 3 6 13.500h5L10.500 21 18 10.500h-5.500z"/>', "Colonnine di Ricarica", "Stazioni di ricarica accanto a un parcheggio (amenity=charging_station)", "Colonnina di ricarica"],
    ["untagged", '<path d="M8.500 8.500a3.500 3.500 0 1 1 5 3.200c-1.200.6-1.500 1.300-1.500 2.800M12 18.500v.1"/>', "Senza Tag Principale", "Sembrano parcheggi o posti (parking=*, parking_space=*, building=parking), ma manca amenity", "Parcheggio senza tag principale"],
  ];
  const RESERVED = [
    ["disabled", "#facc15", "Disabili", "Posti per persone con disabilità"],
    ["parent", "#c026d3", "Famiglie", "Posti per genitori con bambini"],
    ["charging", "#16a34a", "Ricarica", "Posti per la ricarica dei veicoli elettrici"],
    ["woman", "#f472b6", "Donne", "Posti riservati alle donne"],
    ["man", "#06b6d4", "Uomini", "Posti riservati agli uomini"],
    ["emergency", "#dc2626", "Emergenza", "Posti per i mezzi di emergenza"],
    ["other", "#92734f", "Altre Categorie", "Altri tag capacity:*, per esempio capacity:hgv o capacity:cargo_bike"],
  ];
  const NO_RESERVED = ["no_reserved", "#cbd5e1", "Nessuno Indicato", "Nessun posto riservato indicato su OSM"];
  const PROBLEM_COLOR = "#ea580c";
  const NOTE_COLOR = "#fdba74";
  const PROBLEMS = [
    ["no", "#94a3b8", "Senza Problemi", "Nessun problema trovato dai controlli automatici"],
    ["yes", PROBLEM_COLOR, "Con Problemi", "Qualcosa da controllare su OSM: i dettagli dicono che cosa"],
    ["note", NOTE_COLOR, "Solo un Nodo", "Nessun problema, ma il parcheggio o il posto è un punto: disegnarne l'area è più preciso. I parcheggi interrati e le rastrelliere non contano"],
  ];
  // I problemi trovati dall'API: [titolo, spiegazione].
  const FLAGS = {
    no_entrance: ["Ingresso non mappato", "Parcheggio interrato o multipiano, ma non c'è nessun amenity=parking_entrance entro 100 m."],
    no_payment: ["Pagamento non mappato", "Parcheggio a pagamento, ma non ci sono sbarre o caselli entro 60 m né parcometri (vending=parking_tickets) entro 200 m."],
    no_charging_station: ["Colonnina non mappata", "Ha posti per la ricarica, ma non c'è nessuna amenity=charging_station entro 100 m."],
    duplicate: ["Possibile doppione", "Questo punto è dentro l'area di un altro parcheggio dello stesso tipo: su OSM basta un solo oggetto."],
    disabled_spaces: ["Posti disabili non coerenti", "I singoli posti disabili disegnati qui dentro sono più di quelli in capacity:disabled."],
    capacity_area: ["Capienza improbabile", "La capienza non è adatta all'area: meno di 7 m² o più di 100 m² per ogni posto."],
    capacity_value: ["Capienza non valida", "capacity deve essere un numero intero maggiore di zero, e capacity:* un numero, yes o no."],
    capacity_types: ["Capienze non coerenti", "Una capacity:* è maggiore della capienza totale: capacity deve comprendere tutti i posti."],
    fee_conflict: ["Tariffa non coerente", "fee=no, ma ci sono un prezzo (charge) o dei metodi di pagamento (payment:*)."],
    parking_value: ["Tipo di parcheggio sconosciuto", "Il valore di parking=* non è tra quelli del wiki di OSM."],
    generic_name: ["Nome generico", "name deve contenere un nome proprio, non una descrizione come «Parcheggio»."],
    machine_alone: ["Parcometro senza parcheggio", "Entro 50 m non ci sono parcheggi, posti o strade con la sosta indicata (parking:left, parking:right o parking:both). Forse il parcheggio non è ancora su OSM."],
    space_alone: ["Posto fuori da un parcheggio", "I singoli posti vanno disegnati dentro un'area amenity=parking, che qui manca. Lungo una strada serve amenity=parking con parking=street_side."],
    no_amenity: ["Tag principale mancante", "Ha parking, parking_space o building=parking ma non amenity: di solito manca amenity=parking o amenity=parking_space."],
    machine_tag: ["Parcometro incompleto", "Ha vending=parking_tickets ma non amenity=vending_machine."],
    fee_missing: ["Tariffa da indicare", "C'è un parcometro in questo parcheggio, ma fee manca o è no."],
    spaces_capacity: ["Capienza troppo bassa", "I singoli posti disegnati qui dentro sono più di quelli in capacity."],
    space_area: ["Dimensioni improbabili", "Un posto auto misura 10–15 m², qui sono meno di 5 o più di 40. Se l'area comprende più posti, serve capacity con il loro numero."],
    space_capacity: ["capacity:* su un singolo posto", "Per i singoli posti il tipo va in parking_space, per esempio parking_space=disabled."],
    space_tag: ["parking_space su un parcheggio", "parking_space vale solo per i singoli posti. Se questo è un posto serve amenity=parking_space, altrimenti capacity:disabled e simili."],
    open_way: ["Area non chiusa", "Il parcheggio è una linea aperta: l'ultimo nodo deve coincidere con il primo."],
    overlap: ["Aree sovrapposte", "Più di metà di quest'area è dentro un altro parcheggio dello stesso tipo."],
    old_tags: ["Tag superati", "Usa capacity:disabled invece di disabled_spaces, orientation invece di parking:orientation, bicycle_parking=stands invece di sheffield."],
    entrance_type: ["Tipo di ingresso da indicare", "Un ingresso deve avere parking=underground, multi-storey o rooftop, come il parcheggio a cui porta."],
  };
  const NOTES = {
    on_node: ["È solo un nodo", "Su OSM è un punto. Se dalle foto aeree si vede il contorno, è meglio disegnare l'area."],
  };
  const VEH = Object.fromEntries(VEHICLES.map(([t, paths, name, desc]) => [t, { paths, name, desc }]));
  const KIND = Object.fromEntries([...KINDS, ["space", SPACES[1], "Posto Singolo", "Singolo posto disegnato su OSM (amenity=parking_space)"]].map(([t, color, name, desc]) => [t, { color, name, desc }]));
  const EQUIP = Object.fromEntries(EQUIPMENT.map(([t, paths, name, desc, one]) => [t, { paths, color: EQUIPMENT_COLOR, name, desc, one }]));
  const RES = Object.fromEntries(RESERVED.map(([t, color, name, desc]) => [t, { color, name, desc }]));
  const OSM_TYPE = { n: "node", w: "way", r: "relation" };
  const DATE_FMT = new Intl.DateTimeFormat("it-IT", { dateStyle: "medium", timeStyle: "short", timeZone: "Europe/Rome" });
  const fmtDate = (iso) => (iso && !isNaN(new Date(iso)) ? DATE_FMT.format(new Date(iso)) : "n/d");
  function readJSON(key) { try { return JSON.parse(localStorage.getItem(key)); } catch (err) { return null; } }

  // Filtri: chiavi "v:<veicolo>", "k:<tipo>", "e:<elemento>", "r:<riservati>" e "p:<problemi>".
  // Un parcheggio o un posto è visibile se sono attivi il suo veicolo, il suo tipo, l'esito dei
  // controlli e almeno una delle sue categorie di posti riservati; gli altri elementi se sono
  // attivi il loro tipo e l'esito dei controlli.
  const NEW_KEYS = [...VEHICLES.map(([t]) => "v:" + t), ...PROBLEMS.map(([t]) => "p:" + t)];
  const EQUIPMENT_KEYS = EQUIPMENT.map(([t]) => "e:" + t);
  const ALL_KEYS = [...NEW_KEYS, ...EQUIPMENT_KEYS, ...KINDS.map(([t]) => "k:" + t), "k:space", ...RESERVED.map(([t]) => "r:" + t), "r:no_reserved"];
  let saved = readJSON("pk-filters") || ALL_KEYS;
  if (!saved.some((k) => k.startsWith("v:"))) saved = [...saved, ...NEW_KEYS]; // salvati prima che ci fossero i veicoli
  if (!saved.some((k) => k.startsWith("e:"))) saved = [...saved, ...EQUIPMENT_KEYS, "p:note"];
  const enabled = new Set(saved.filter((k) => ALL_KEYS.includes(k)));
  const passes = (o) => enabled.has("p:" + o.state) && (EQUIP[o.kind] ? enabled.has("e:" + o.kind) : enabled.has("v:" + o.vehicle) && enabled.has("k:" + o.kind)
    && (o.reserved.length ? o.reserved.some((r) => enabled.has("r:" + r)) : enabled.has("r:no_reserved")));

  // Da lontano, con il solo "Con Posti Disegnati" attivo si vedono i parcheggi che ne hanno.
  const onlySpaces = () => enabled.has("k:space") && !KINDS.some(([t]) => enabled.has("k:" + t));

  // ---------------------------------------------------------------- legenda
  // Clic sul nome: mostra/nasconde la categoria (simbolo sbiadito se nascosta).
  // Al passaggio del mouse: descrizione e totale in Italia.
  const legendItems = {};
  const ACT = new Set(["k:none", "p:yes"]); // categorie su cui c'è da lavorare: in evidenza
  function legendGroup(title, options, prefix, items, swatch) {
    const group = UI.legendGroup(title, { ...options, parent: document.getElementById("legend-osm") });
    for (const [t, color, name, desc] of items) {
      const key = prefix + t;
      const btn = document.createElement("button");
      btn.className = ACT.has(key) ? "lg-item act" : "lg-item";
      btn.type = "button";
      btn.setAttribute("aria-pressed", String(enabled.has(key)));
      btn.innerHTML = `${swatch(color, t)}<span class="name">${name}</span>
        <span class="lg-n"></span><span class="tip">${desc}<span class="count"></span></span>`;
      btn.addEventListener("click", () => {
        enabled.has(key) ? enabled.delete(key) : enabled.add(key);
        btn.setAttribute("aria-pressed", String(enabled.has(key)));
        localStorage.setItem("pk-filters", JSON.stringify([...enabled]));
        updateFilteredBadge();
        render(); // i filtri lavorano sui dati già scaricati: nessuna nuova richiesta
      });
      legendItems[key] = btn;
      group.append(btn);
    }
  }
  function showAll() {
    ALL_KEYS.forEach((k) => enabled.add(k));
    Object.values(legendItems).forEach((b) => b.setAttribute("aria-pressed", "true"));
    localStorage.removeItem("pk-filters");
    updateFilteredBadge();
    render();
  }
  const updateFilteredBadge = () => UI.setFiltered(!ALL_KEYS.every((k) => enabled.has(k)), showAll);
  legendGroup("Veicolo", { scope: "nella vista" }, "v:", VEHICLES, (paths) => `<span class="glyph">${glyph(paths)}</span>`);
  legendGroup("Capienza", { ring: "Anello Esterno" }, "k:", KINDS, (color) => `<span class="swatch" style="background:${color}"></span>`);
  legendGroup("Posti Singoli", { ring: "Anello Medio" }, "k:", [SPACES], (color) => `<span class="swatch" style="background:${color}"></span>`);
  legendGroup("Controlli", { ring: "Anello Interno" }, "p:", PROBLEMS, (color, t) => `<span class="swatch ${t === "yes" ? "problem" : ""}" style="background:${color}"></span>`);
  legendGroup("Altri Elementi", { ring: "Anello Esterno", open: false }, "e:", EQUIPMENT, (paths) => `<span class="glyph square" style="background:${EQUIPMENT_COLOR}">${glyph(paths)}</span>`);
  legendGroup("Posti Riservati", { ring: "Anello Medio", open: false }, "r:", [...RESERVED, NO_RESERVED], (color, t) =>
    `<span class="swatch ring${t === "no_reserved" ? " none" : ""}" style="border-color:${color}"></span>`);

  const national = {}; // totali in Italia, da /v1/stats
  // Oggetti di ogni categoria nella vista (prima dei filtri). I singoli posti contano solo
  // tra i posti riservati e i controlli, che valgono anche per loro.
  function updateLegendCounts(tally, lots, spaces) {
    for (const key of ALL_KEYS) {
      const total = /^[rp]:/.test(key) ? lots + spaces : lots;
      const n = tally[key] || 0;
      const el = legendItems[key].querySelector(".lg-n");
      el.textContent = total ? num(n) : "";
      el.title = total ? `${PCT.format(n / total)} di ${num(total)} nella vista` : "";
      // Nella spiegazione il totale in Italia, se non è già il numero della riga.
      const all = national[key];
      legendItems[key].querySelector(".count").innerHTML = all === undefined || all === n ? "" : ` · <b>${num(all)}</b> in Italia`;
    }
  }

  // ---------------------------------------------------------------- mappa
  // Senza posizione nell'indirizzo si riparte dall'ultima vista.
  const savedView = readJSON("pk-view");
  const map = UI.createMap(cfg, savedView && { center: savedView.center || cfg.center, zoom: savedView.zoom ?? cfg.zoom });

  // ---------------------------------------------------------------- simboli
  // Gli elementi che non sono parcheggi sono quadrati; i singoli posti sono aree (vedi "livelli").
  // Come sugli altri siti: un cerchio del colore della categoria principale (qui la
  // capienza) con il disegno del veicolo, e attorno un anello con un tratto per ogni
  // categoria di posti riservati. Un punto arancione segnala un problema.
  // Le immagini si disegnano quando servono: "pk|veicolo|tipo|riservati|problemi".
  const iconKey = (o) => `pk|${o.vehicle}|${o.kind}|${o.reserved.join(",")}|${o.state === "yes" ? 1 : ""}`;
  const iconScale = (o) => (EQUIP[o.kind] ? 0.8 : o.capacity >= 100 ? 1.2 : o.capacity >= 50 ? 1.08 : 0.96);
  const SHAPES = Object.fromEntries([...VEHICLES, ...EQUIPMENT].map(([t, paths]) => [t, ParkingMap.shapesOf(paths)]));
  function drawIcon(key) {
    const [, vehicle, kind, list, problems] = key.split("|"), square = !!EQUIP[kind];
    const reserved = list ? list.split(",") : [];
    return ParkingMap.drawSymbol({ square, color: square ? EQUIPMENT_COLOR : KIND[kind].color, shapes: SHAPES[square ? kind : vehicle],
      arcs: reserved.map((name, i) => [RES[name].color, i / reserved.length, (i + 1) / reserved.length]),
      badge: problems && ((g, disc, x, y) => { disc(x, y, 4.6, "#fff"); disc(x, y, 3.4, PROBLEM_COLOR); }) });
  }
  map.on("styleimagemissing", (e) => {
    if (e.id.startsWith("pk|") && !map.hasImage(e.id)) map.addImage(e.id, drawIcon(e.id), { pixelRatio: ParkingMap.RATIO });
  });

  // ---------------------------------------------------------------- livelli
  const empty = { type: "FeatureCollection", features: [] };
  // Lo stile può cambiare dopo l'avvio (mappa di base di riserva): i livelli si
  // aggiungono a ogni caricamento.
  map.on("style.load", () => {
    if (map.getSource("parkings")) return;
    for (const id of ["areas", "shape", "parkings"]) map.addSource(id, { type: "geojson", data: empty });
    // Da vicino: l'area di ogni parcheggio, appena colorata, e sopra i singoli posti.
    const LOT = ["!", ["get", "space"]], SPACE = ["get", "space"], byZoom = (...stops) => ["interpolate", ["linear"], ["zoom"], ...stops];
    map.addLayer({ id: "lots", type: "fill", source: "areas", filter: LOT, paint: { "fill-color": ["get", "color"], "fill-opacity": 0.14 } });
    map.addLayer({ id: "lots-line", type: "line", source: "areas", filter: LOT, paint: { "line-color": ["get", "color"], "line-width": 1.2, "line-opacity": 0.7 } });
    map.addLayer({ id: "spaces", type: "fill", source: "areas", filter: SPACE, paint: { "fill-color": ["get", "color"], "fill-opacity": 0.7 } });
    map.addLayer({ id: "spaces-line", type: "line", source: "areas", filter: SPACE,
      paint: { "line-color": ["case", ["get", "problem"], PROBLEM_COLOR, "#fff"],
               "line-width": byZoom(15, 0.3, 17, ["case", ["get", "problem"], 1.4, 0.8], 19, ["case", ["get", "problem"], 2.6, 1.2]) } });
    // Contorno dell'oggetto aperto nei dettagli.
    map.addLayer({ id: "shape-fill", type: "fill", source: "shape", filter: ["==", ["geometry-type"], "Polygon"],
      paint: { "fill-color": "#2563eb", "fill-opacity": 0.15 } });
    map.addLayer({ id: "shape-line", type: "line", source: "shape", filter: ["!=", ["geometry-type"], "Point"],
      paint: { "line-color": "#2563eb", "line-width": 2.5 } });
    // Posti senza area: quelli su un nodo, e tutti da più lontano.
    map.addLayer({ id: "space-points", type: "circle", source: "parkings", filter: SPACE,
      paint: { "circle-color": ["get", "color"], "circle-radius": byZoom(13, 1.8, 15, 3, 17, 5, 19, 8),
               "circle-stroke-width": byZoom(13, 0.4, 16, 1.5), "circle-stroke-color": ["case", ["get", "problem"], PROBLEM_COLOR, "#fff"] } });
    map.addLayer({ id: "parkings", type: "symbol", source: "parkings", filter: LOT,
      layout: { "icon-image": ["get", "icon"], "icon-allow-overlap": true, "icon-ignore-placement": true,
                "icon-size": ["interpolate", ["linear"], ["zoom"], 11, ["*", 0.5, ["get", "far"]], 14, ["*", 0.75, ["get", "far"]], 17, ["get", "scale"]],
                // sopra i parcheggi con più informazioni, sotto quelli senza
                "symbol-sort-key": ["get", "order"] } });
    render();
  });
  // Al clic vince ciò che sta sopra; il parcheggio risponde in tutta la sua area.
  const CLICKABLE = ["parkings", "space-points", "spaces", "lots"];
  function hit({ x, y }, around = 0) {
    const layers = (mode === "osm" ? CLICKABLE : openData.CLICKABLE).filter((id) => map.getLayer(id));
    const found = layers.length ? map.queryRenderedFeatures([[x - around, y - around], [x + around, y + around]], { layers }) : [];
    return layers.map((id) => found.find((f) => f.layer.id === id)).find(Boolean);
  }
  map.on("mousemove", (e) => { map.getCanvas().style.cursor = hit(e.point) ? "pointer" : ""; });
  map.on("click", (e) => {
    let f = hit(e.point);
    if (!f || f.layer.id === "lots") f = hit(e.point, HOVER.matches ? 2 : 8) || f; // i posti sono piccoli, specie con il dito
    if (f) (mode === "osm" ? openPopup : openData.open)(f.properties.id, UI.pointOf(f));
  });
  map.once("style.load", openFromAddress);
  map.on("moveend", () => {
    const c = map.getCenter();
    localStorage.setItem("pk-view", JSON.stringify({ center: [c.lng, c.lat], zoom: map.getZoom() }));
    updateView();
  });

  // ---------------------------------------------------------------- dati per tile
  const POINTS_FROM_TZ = 13;
  const data = ParkingMap.tiles(map, { url: `${API}/v1/parkings`, pointsFrom: POINTS_FROM_TZ, shapesFrom: 15, draw: render,
    active: () => mode === "osm", retry: reload });
  const update = data.update;

  // ---------------------------------------------------------------- disegno
  const STATE = { problems: "yes", notes: "note" };
  // "tipo|riservati|veicolo|esito dei controlli", e "|spaces" per i parcheggi con i posti disegnati.
  const parseCombo = (key) => {
    const [kind, list, vehicle, state, spaces] = key.split("|");
    return { kind, reserved: list ? list.split(",") : [], vehicle, state: STATE[state] || "no", spaces: !!spaces };
  };

  let listed = [], onlyClusters = false; // oggetti singoli visibili, per l'elenco

  function render() {
    if (mode !== "osm") return;
    const seen = new Set(), points = [], areas = [], clusters = [];
    listed = [];
    const counts = {};
    const [w, s, e, n] = map.getBounds().toArray().flat();
    let lots = 0, spaces = 0; // parcheggi e altri elementi, singoli posti
    const tally = (o, k) => {
      const space = o.kind === "space", reserved = o.reserved.length ? o.reserved : ["no_reserved"];
      if (space) spaces += k; else lots += k;
      for (const key of ["p:" + o.state, ...(EQUIP[o.kind] ? ["e:" + o.kind] : reserved.map((r) => "r:" + r)),
        ...(EQUIP[o.kind] || space ? [] : ["v:" + o.vehicle, "k:" + o.kind]), ...(o.spaces ? ["k:space"] : [])])
        counts[key] = (counts[key] || 0) + k;
    };
    data.each((t) => {
      for (const f of t.features) {
        const p = f.properties, [lon, lat] = f.geometry.coordinates;
        const inView = lon >= w && lon <= e && lat >= s && lat <= n;
        if (t.clustered) {
          if (inView) for (const [key, k] of Object.entries(p.counts)) tally(parseCombo(key), k);
          clusters.push(f);
          continue;
        }
        if (seen.has(p.id)) continue;
        seen.add(p.id);
        const o = { vehicle: p.vehicle, kind: p.kind, reserved: p.reserved, capacity: p.capacity, spaces: !!p.has_spaces, state: p.flags ? "yes" : p.notes ? "note" : "no" };
        if (inView) tally(o, 1);
        if (!passes(o)) continue;
        if (inView) listed.push({ id: p.id, at: [lon, lat], ...o });
        // Da lontano (far) gli altri elementi sono piccoli: contano i parcheggi.
        const space = p.kind === "space", base = { id: p.id, lon, lat, space, color: colorOf(o), problem: o.state === "yes" };
        if (p.shape && !EQUIP[p.kind]) areas.push({ type: "Feature", geometry: p.shape, properties: base });
        if (space && p.shape) continue; // basta l'area
        points.push({ type: "Feature", geometry: f.geometry, properties: space ? base
          : { ...base, icon: iconKey(o), scale: iconScale(o), far: EQUIP[p.kind] ? 0.45 : iconScale(o), order: EQUIP[p.kind] ? -1 : p.kind === "none" ? 0 : 1 + p.reserved.length } });
      }
    });
    draw(areas, points, clusters);
    updateLegendCounts(counts, lots, spaces);
    onlyClusters = clusters.length > 0 && !listed.length;
    UI.refreshObjects();
    if (clusters.length || (points.length + areas.length && map.getSource("parkings"))) UI.drawn();
  }

  function draw(areas, points, clusters) {
    map.getSource("areas")?.setData({ type: "FeatureCollection", features: areas });
    map.getSource("parkings")?.setData({ type: "FeatureCollection", features: points }); // gli aggregati non aspettano la mappa di base
    renderClusters(clusters);
  }

  // Un posto ha il colore della categoria a cui è riservato.
  const colorOf = (o) => (EQUIP[o.kind] || (o.kind === "space" && RES[o.reserved[0]]) || KIND[o.kind]).color;

  // Elenco degli oggetti nella vista: la stessa scheda, aperta anche da tastiera.
  const titleOf = ({ vehicle, kind, reserved, capacity }) => (EQUIP[kind] ? EQUIP[kind].one
    : kind === "space" ? (capacity > 1 ? "Posti" : "Posto") + (reserved.length ? (capacity > 1 ? " riservati" : " riservato") : " auto") : vehicle === "car" ? "Parcheggio" : `Parcheggio per ${VEH[vehicle].name.toLowerCase()}`);
  const objects = {
    title: "Parcheggi ed elementi nella vista",
    rows: () => (onlyClusters ? "Avvicinati per vedere i singoli parcheggi" : listed.map((o) => ({
      id: o.id, at: o.at, color: colorOf(o), title: titleOf(o),
      sub: [EQUIP[o.kind] || (o.kind === "space" && !(o.capacity > 1)) ? "" : o.capacity ? `${num(o.capacity)} ${o.capacity === 1 ? "posto" : "posti"}` : KIND[o.kind].name,
        ...o.reserved.map((r) => RES[r].name), o.state === "yes" ? "Con Problemi" : o.state === "note" ? "Solo un Nodo" : ""].filter(Boolean).join(" · "),
    }))),
    open: (row) => openPopup(row.id, row.at),
  };

  // Aggregati: esterno = capienza e altri elementi, medio = quota degli oggetti con i singoli
  // posti disegnati e con ciascuna categoria di posti riservati, interno = quota degli oggetti
  // con problemi o solo su un nodo.
  function countCluster(counts) {
    const c = { total: 0, spaces: 0, vehicles: {}, kinds: {}, equipment: {}, reserved: {}, states: {} }, drawnOnly = onlySpaces();
    const add = (to, t, n) => { to[t] = (to[t] || 0) + n; };
    for (const [key, n] of Object.entries(counts)) {
      const o = parseCombo(key);
      // Un posto disegnato non è un parcheggio in più.
      if (o.kind === "space" || !passes(drawnOnly && o.spaces ? { ...o, kind: "space" } : o)) continue;
      if (o.spaces && enabled.has("k:space")) c.spaces += n;
      if (EQUIP[o.kind]) add(c.equipment, o.kind, n);
      else { add(c.kinds, o.kind, n); add(c.vehicles, o.vehicle, n); }
      for (const r of o.reserved) add(c.reserved, r, n);
      add(c.states, o.state, n);
      c.total += n;
    }
    return c;
  }
  const pieElement = (c) => ParkingMap.pie(c.total, {
    outer: [...KINDS.map(([t, color]) => [color, c.kinds[t] || 0]), [EQUIPMENT_COLOR, sumOf(c.equipment)]],
    middle: [[SPACES[1], c.spaces], ...RESERVED.map(([t, color]) => [color, c.reserved[t] || 0])],
    middleTotal: Math.max(c.total, c.spaces + sumOf(c.reserved)),
    inner: [[PROBLEM_COLOR, c.states.yes || 0], [NOTE_COLOR, c.states.note || 0]],
  });

  // Lo stesso contenuto in una frase, per chi usa la tastiera o un lettore di schermo.
  const pieLabel = (c) => `${num(c.total)} tra parcheggi e altri elementi, ${num(c.kinds.none || 0)} parcheggi senza capienza, ${num(c.spaces)} con i posti disegnati, ${
    num(c.states.yes || 0)} oggetti con problemi: ingrandisci`;

  function pieDetails(c) {
    const { yes, note } = c.states, others = sumOf(c.equipment);
    const row = (sw, name, n) => ParkingMap.pieRow(sw, name, n, c.total), ringRows = ParkingMap.pieRing;
    const rows = (defs, counts, sw) => defs.filter(([t]) => counts[t]).map(([t, v, name]) => row(sw(v), name, counts[t])).join("");
    const dot = (color) => `<span class="sw" style="background:${color}"></span>`;
    const groups = [
      rows(VEHICLES, c.vehicles, glyph),
      ringRows("Anello Esterno", rows(KINDS, c.kinds, dot) + (others ? row(dot(EQUIPMENT_COLOR), "Altri Elementi", others) : "")),
      ringRows("Anello Medio", (c.spaces ? row(dot(SPACES[1]), SPACES[2], c.spaces) : "") + rows(RESERVED, c.reserved, (color) => `<span class="sw ring" style="border-color:${color}"></span>`)),
      ringRows("Anello Interno", (yes ? row(dot(PROBLEM_COLOR), "Con Problemi", yes) : "") + (note ? row(dot(NOTE_COLOR), "Solo un Nodo", note) : "")),
    ];
    return `<b>${num(c.total)} tra parcheggi e altri elementi</b><table>${groups.join("")}</table>`;
  }
  const renderClusters = ParkingMap.clusterLayer(map, { count: countCluster, element: pieElement, label: pieLabel, details: pieDetails });

  // ---------------------------------------------------------------- dettagli
  const CAPACITY_NAME = {
    capacity: "Posti Totali", "capacity:disabled": "Disabili", "capacity:parent": "Famiglie", "capacity:parents": "Famiglie",
    "capacity:baby": "Famiglie", "capacity:charging": "Ricarica", "capacity:woman": "Donne", "capacity:women": "Donne",
    "capacity:man": "Uomini", "capacity:men": "Uomini", "capacity:emergency": "Emergenza",
    "capacity:cargo_bike": "Bici Cargo", "capacity:hgv": "Mezzi Pesanti", "capacity:bus": "Autobus", "capacity:motorcycle": "Moto",
    "capacity:caravan": "Roulotte", "capacity:motorhome": "Camper", "capacity:bicycle": "Biciclette",
  };
  const isCapacity = (k) => k === "capacity" || k.startsWith("capacity:");
  const capacityValue = (v) => (/^\d+$/.test(v) ? num(+v) : { yes: "Sì", no: "No" }[v] || esc(v));
  const badge = ({ color, name, desc }) => UI.badge(name, color, desc);

  // Le informazioni più utili, in italiano; tutte le altre sono nella tabella dei tag.
  const TYPE_NAME = {
    surface: "A raso", underground: "Interrato", "multi-storey": "Multipiano", rooftop: "Sul tetto", street_side: "A lato della strada",
    lane: "Sulla carreggiata", on_kerb: "Sul marciapiede", half_on_kerb: "In parte sul marciapiede", shoulder: "Sulla banchina",
    layby: "Piazzola di sosta", carports: "Tettoie", sheds: "Capanni", garage_boxes: "Box auto",
  };
  const RACK_NAME = {
    stands: "Archetti", wall_loops: "Rastrelliera bloccaruota", safe_loops: "Bloccaruota con fissaggio del telaio", rack: "Rastrelliera",
    ground_slots: "Fessure nel terreno", lockers: "Box chiusi", verona_rack: "Rastrelliera tipo Verona", shed: "Tettoia chiusa",
    anchors: "Ancoraggi a parete", building: "Edificio", wave: "Rastrelliera a onda", bollard: "Paletti", wide_stands: "Archetti larghi",
    floor: "Area senza rastrelliere", handlebar_holder: "Aggancio al manubrio", saddle_holder: "Aggancio alla sella", "two-tier": "A due piani",
    informal: "Informale",
  };
  const ACCESS_NAME = { yes: "Pubblico", public: "Pubblico", permissive: "Consentito dal proprietario", customers: "Solo clienti", private: "Privato",
    permit: "Con permesso", residents: "Residenti", employees: "Dipendenti", destination: "Solo a destinazione", members: "Solo abbonati", no: "Vietato" };
  const YES_NO = { yes: "Sì", no: "No" };
  const FACTS = [
    ["parking", "Tipo", TYPE_NAME], ["bicycle_parking", "Tipo", RACK_NAME], ["access", "Accesso", ACCESS_NAME],
    ["fee", "A pagamento", YES_NO], ["charge", "Tariffa"], ["maxstay", "Sosta massima"], ["maxheight", "Altezza massima"],
    ["covered", "Coperto", YES_NO], ["cargo_bike", "Bici cargo", { ...YES_NO, designated: "Posti dedicati" }],
    ["park_ride", "Park and ride", YES_NO], ["opening_hours", "Orari"], ["ref", "Numero"], ["operator", "Gestore"],
  ];
  // Gli altri elementi: nome più preciso, secondo il tag.
  const EXACT = { payment_terminal: "Cassa automatica", payment_centre: "Cassa", ticket_validator: "Validatrice di biglietti",
    toll_booth: "Casello", height_restrictor: "Limitatore di altezza", sliding_gate: "Cancello scorrevole" };
  const PAYMENTS = { coins: "monete", notes: "banconote", cash: "contanti", cards: "carte", credit_cards: "carte di credito", debit_cards: "bancomat",
    contactless: "contactless", app: "app", telepass: "Telepass" };
  const payments = (tags) => Object.keys(PAYMENTS).filter((k) => tags["payment:" + k] === "yes").map((k) => PAYMENTS[k]).join(", ");
  // Ciò che altri strumenti (StreetComplete, JOSM, Osmose) chiedono per ogni parcheggio: manca
  // quasi ovunque, quindi è solo un suggerimento.
  const USEFUL = [["parking", "il tipo"], ["access", "l'accesso"], ["fee", "se si paga"]];
  const factValue = (v, names) => esc((names && (names[v] || names[v.toLowerCase()])) || v);
  // Solo indirizzi http(s): il valore viene dai tag OSM, modificabili da chiunque.
  function website(tags) {
    for (const k of ["website", "contact:website", "url"]) {
      try {
        const u = new URL(tags[k]);
        if (u.protocol === "https:" || u.protocol === "http:") return u.href;
      } catch (err) { /* assente o non valido */ }
    }
    return null;
  }

  // Pulsanti dei dettagli, in entrambe le schede. data-josm: { lat, lon, select } apre un
  // oggetto, { lat, lon, tags } ne aggiunge uno; data-copy copia i tag e apre data-open.
  const CHANGESET = { comment: "Parcheggi", hashtags: "#parcheggi" };
  const idUrl = (query, hash) => `https://www.openstreetmap.org/edit?editor=id${query}#${new URLSearchParams({ ...hash, ...CHANGESET }).toString().replace(/\+/g, "%20")}`;
  const JOSM = "http://127.0.0.1:8111";
  document.addEventListener("click", async (e) => {
    const copy = e.target.closest("[data-copy]");
    if (copy) {
      // Prima copia (la pagina deve avere il focus), poi apri iD in una nuova scheda.
      let ok = true;
      try { await navigator.clipboard.writeText(copy.dataset.copy); } catch (err) { ok = false; }
      const win = window.open(copy.dataset.open, "_blank");
      if (win) win.opener = null; else location.href = copy.dataset.open;
      flash(copy, ok ? "Tag copiati: incollali in iD ✓" : "Copia dei tag non riuscita");
      return;
    }
    const b = e.target.closest("[data-josm]");
    if (!b) return;
    const { lat, lon, select, tags } = JSON.parse(b.dataset.josm), d = 0.0008;
    const q = new URLSearchParams({ left: (lon - d).toFixed(6), right: (lon + d).toFixed(6), bottom: (lat - d).toFixed(6),
      top: (lat + d).toFixed(6), ...(select && { select }), changeset_comment: CHANGESET.comment, changeset_hashtags: CHANGESET.hashtags });
    try {
      await fetch(`${JOSM}/load_and_zoom?${q}`, { mode: "no-cors" });
      if (tags) await fetch(`${JOSM}/add_node?lon=${lon}&lat=${lat}&addtags=${encodeURIComponent(tags)}`, { mode: "no-cors" });
      flash(b, "Inviato a JOSM ✓");
    } catch (err) {
      flash(b, "JOSM non risponde (controllo remoto attivo?)");
    }
  });

  const showShape = (geometry) => map.getSource("shape")?.setData(geometry ? { type: "Feature", properties: {}, geometry } : empty);

  // Il parcheggio aperto è nell'indirizzo (?r=w123, vedi ui.js), che così si può condividere.
  async function openFromAddress() {
    const id = UI.linkedId;
    if (openData.owns(id)) { openData.openLinked(id); return; }
    if (!/^[nwr]\d{1,18}$/.test(id || "")) return;
    try {
      const { geometry } = await UI.getJSON(`${API}/v1/parkings/${id}`);
      if (map.getZoom() < POINTS_FROM_TZ || !map.getBounds().contains(geometry.coordinates)) map.jumpTo({ center: geometry.coordinates, zoom: 17 });
      openPopup(id, geometry.coordinates);
    } catch (err) {
      UI.notice(err.status === 404 ? "Il parcheggio del link non è più su OSM" : UI.errorText(err), "Chiudi", () => UI.notice());
    }
  }

  async function openPopup(id, lngLat) {
    const popup = UI.openDetails(lngLat, () => showShape(null), id);
    let d;
    try {
      const res = await fetch(`${API}/v1/parkings/${encodeURIComponent(id)}`);
      if (res.status === 404) throw new Error("oggetto non più presente su OSM");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      d = await res.json();
    } catch (err) {
      popup.setHTML(`Impossibile caricare i dettagli: ${esc(err.message)}`);
      return;
    }
    if (!popup.isOpen()) return; // chiuso, o ne è stato aperto un altro
    const p = d.properties, tags = p.tags, [lon, lat] = d.geometry.coordinates;
    showShape(p.shape);
    const space = p.kind === "space", equipment = EQUIP[p.kind], flags = p.flags || [], notes = p.notes || [];
    const title = (equipment && (EXACT[tags.amenity] || EXACT[tags.barrier])) || titleOf(p);
    const useful = p.vehicle === "car" && !space ? USEFUL.filter(([k]) => !tags[k] && !(k === "fee" && flags.includes("fee_missing"))) : [], pay = payments(tags);
    const messages = (keys, texts) => keys.map((k) => texts[k] || [k, ""]).map(([name, text]) => `<li><b>${esc(name)}</b><br>${esc(text)}</li>`).join("");
    const incomplete = p.kind === "none" || p.kind === "partial";
    const facts = FACTS.filter(([k]) => tags[k]);
    const type = OSM_TYPE[p.id[0]], osmId = p.id.slice(1);
    const address = [tags["addr:street"], tags["addr:housenumber"]].filter(Boolean).join(", ");
    const capacity = Object.keys(tags).filter(isCapacity).sort((a, b) => a.localeCompare(b));
    const site = website(tags);
    popup.setHTML(`<div class="popup">
      <h2>${esc(tags.name || title)}</h2>
      ${tags.name && p.vehicle !== "car" ? `<div class="addr">${title}</div>` : ""}
      ${address ? `<div class="addr">${esc(address)}</div>` : ""}
      <div class="badges">${badge(equipment || KIND[p.kind])}
        ${p.reserved.map((r) => badge(RES[r])).join("")}</div>
      ${flags.length ? `<div class="problems"><b>Da controllare su OSM</b><ul>${messages(flags, FLAGS)}</ul></div>` : ""}
      ${notes.length ? `<div class="problems notes"><b>Si può migliorare</b><ul>${messages(notes, NOTES)}</ul></div>` : ""}
      ${capacity.length || p.spaces_inside ? `<table class="capacity">${capacity.map((k) =>
        `<tr><th title="${esc(k)}">${esc(CAPACITY_NAME[k] || k.slice(9).replace(/_/g, " "))}</th><td>${capacityValue(tags[k])}</td></tr>`).join("")}${p.spaces_inside ? `<tr><th>Posti singoli disegnati qui dentro</th><td>${num(p.spaces_inside)}</td></tr>` : ""}</table>`
        : space || equipment ? "" : '<div class="muted">Nessuna informazione sulla capienza.</div>'}
      ${facts.length || pay ? `<table class="facts">${facts.map(([k, name, names]) =>
        `<tr><th title="${esc(k)}">${name}</th><td>${factValue(tags[k], names)}</td></tr>`).join("")}${pay ? `<tr><th title="payment:*">Pagamento</th><td>${esc(pay)}</td></tr>` : ""}</table>` : ""}
      ${useful.length ? `<div class="muted small-note">Tag utili che mancano: ${useful.map(([k, name]) => `<code>${k}</code> (${name})`).join(", ")}.</div>` : ""}
      <div class="links"><a href="${esc(p.url)}" target="_blank" rel="noopener">OSM ${type}/${osmId}</a>
        ${site ? `<a href="${esc(site)}" target="_blank" rel="noopener">Sito web</a>` : ""}</div>
      <div class="editors">
        <a class="ed${incomplete || flags.length || notes.length ? " primary" : ""}" href="${esc(idUrl(`&${type}=${osmId}`))}" target="_blank" rel="noopener">${
          incomplete ? "Aggiungi la capienza in iD" : "Modifica in iD"}</a>
        <button type="button" class="ed" data-josm="${esc(JSON.stringify({ lat, lon, select: type + osmId }))}">Apri in JOSM</button></div>
      ${UI.tagsTable(tags)}
      <div class="muted small-note">Ultima modifica su OSM: ${fmtDate(p.edited_at)} (versione ${num(p.version)})</div>
    </div>`);
  }

  // ---------------------------------------------------------------- stato dei dati
  async function loadStatus() {
    try {
      const res = await fetch(`${API}/v1/status`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const s = await res.json();
      const errors = Object.keys(s.errors || {});
      const lagMin = s.osm?.data_timestamp ? (Date.now() - new Date(s.osm.data_timestamp)) / 60000 : Infinity;
      let state = "ok", text = "Dati aggiornati";
      if (errors.length) { state = "bad"; text = "Problema di aggiornamento: " + errors.join(", "); }
      else if (!s.osm || s.osm.feed_status !== "ready" || !s.data) { state = "updating"; text = "Importazione dei dati OSM in corso"; }
      else if (lagMin > 60) { state = "updating"; text = "Aggiornamento dei dati OSM in corso"; }
      UI.setStatus(state, text, `
        <div>Dati OSM aggiornati al: ${fmtDate(s.osm?.data_timestamp)}</div>
        <div>Mappa aggiornata ai dati OSM del: ${fmtDate(s.current_as_of)}</div>
        ${s.compare ? `<div>Confronto con i dati aperti del: ${fmtDate(s.compare.built_at)}</div>` : ""}
        ${s.datasets_failed?.length ? `<div>${num(s.datasets_failed.length)} elenchi dei comuni non sono stati riletti: restano i dati precedenti</div>` : ""}`);
      // Dati nuovi sul server: la mappa si aggiorna senza ricaricare la pagina.
      const fresh = [data.refresh(s.data?.generation), openData.refresh(s.compare?.generation)];
      if (fresh.some(Boolean)) updateView();
    } catch (err) {
      UI.setStatus("bad", "API non raggiungibile", `<div>${esc(API)}</div>`);
    }
  }

  async function loadStats() {
    try {
      const s = await (await fetch(`${API}/v1/stats`)).json();
      const total = { v: s.vehicles && ((t) => s.vehicles[t].total),
                      k: (t) => (t === "space" ? Object.values(s.vehicles || {}).reduce((a, v) => a + (v.with_spaces || 0), 0) : s.kinds[t]),
                      r: (t) => s.reserved[t], e: (t) => s.kinds[t], p: (t) => ({ yes: s.problems, note: s.notes, no: s.total - s.problems - (s.notes || 0) })[t] };
      for (const key of ALL_KEYS) national[key] = total[key[0]]?.(key.slice(2));
      render();
      const { car, bicycle, motorcycle } = s.vehicles || {};
      document.getElementById("totals").innerHTML = car?.total ? `In Italia ci sono <b>${num(car.total)}</b> parcheggi per auto,
        <b>${PCT.format(car.with_capacity / car.total)}</b> con la capienza (<b>${num(car.capacity)}</b> posti in tutto),
        <b>${num(bicycle.total)}</b> per biciclette e <b>${num(motorcycle.total)}</b> per moto.${car.with_spaces ? ` <b>${num(car.with_spaces)}</b> parcheggi per auto
        hanno i singoli posti disegnati al loro interno.` : ""}${s.kinds.payment ? ` Ci sono anche <b>${num(s.kinds.payment)}</b> tra parcometri e casse.` : ""}` : "";
    } catch (err) { /* i totali sono facoltativi */ }
  }

  // ---------------------------------------------------------------- schede
  // "osm" è la mappa dei parcheggi di OSM, "data" il confronto con i dati aperti dei comuni
  // (?vista=dati, opendata.js). Una sola disegna: l'altra toglie ciò che ha sulla mappa.
  const VISTA = { dati: "data", parcheggi: "osm" };
  const linked = UI.linkedId || "";
  let mode = VISTA[params.get("vista")] || (localStorage.getItem("pk-mode") === "data" ? "data" : "osm");
  const openData = OpenDataView({ map, API, VEHICLES, EQUIPMENT, OSM_TYPE, idUrl, fmtDate, active: () => mode === "data", retry: reload,
    showShape, openInOSM: (id, at) => { setMode("osm"); openPopup(id, at); } });
  if (linked) mode = openData.owns(linked) ? "data" : "osm";
  const tabs = document.querySelectorAll("#toolbar [data-mode]");
  tabs.forEach((b) => b.addEventListener("click", () => setMode(b.dataset.mode)));
  function updateView() { return mode === "osm" ? update() : openData.update(); }
  function reload() { updateView(); loadStatus(); loadStats(); openData.loadDatasets(); }
  function setMode(next) {
    mode = next;
    localStorage.setItem("pk-mode", mode);
    const url = new URL(location.href);
    if (mode === "data") url.searchParams.set("vista", "dati"); else url.searchParams.delete("vista");
    history.replaceState(history.state, "", url);
    tabs.forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.mode === mode)));
    document.getElementById("legend-osm").hidden = mode !== "osm";
    document.getElementById("legend-data").hidden = mode !== "data";
    UI.dataError(null);
    UI.closeDetails();
    if (mode === "osm") { openData.clear(); updateFilteredBadge(); UI.setCompleteness(null); UI.setObjects(objects); }
    else { draw([], [], []); openData.show(); }
    updateView();
  }

  setMode(mode);
  loadStatus();
  loadStats();
  openData.loadDatasets();
  setInterval(() => { loadStatus(); loadStats(); openData.loadDatasets(); }, 5 * 60 * 1000);
})();
