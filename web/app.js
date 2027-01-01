/* Parcheggi per auto, biciclette e moto di OpenStreetMap in Italia: capienza, singoli
   posti, parcometri, ingressi e possibili problemi di mappatura.
   Plain JS + MapLibre, nessun passaggio di build. */
(function () {
  "use strict";

  const { esc, num, HOVER, flash } = UI; // interfaccia comune (ui.js)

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
  const PCT = new Intl.NumberFormat("it-IT", { style: "percent", maximumFractionDigits: 1 });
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
    const group = UI.legendGroup(title, options);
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
  updateFilteredBadge();
  const glyph = (paths) => `<svg class="icon" viewBox="0 0 24 24" aria-hidden="true">${paths}</svg>`;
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
  const RATIO = 3, SIZE = 34;
  const iconKey = (o) => `pk|${o.vehicle}|${o.kind}|${o.reserved.join(",")}|${o.state === "yes" ? 1 : ""}`;
  const iconScale = (o) => (EQUIP[o.kind] ? 0.8 : o.capacity >= 100 ? 1.2 : o.capacity >= 50 ? 1.08 : 0.96);
  // I disegni della legenda come forme per il canvas: [forma, spessore].
  const SHAPES = Object.fromEntries([...VEHICLES, ...EQUIPMENT].map(([t, paths]) => {
    const svg = new DOMParser().parseFromString(`<svg xmlns="http://www.w3.org/2000/svg">${paths}</svg>`, "image/svg+xml").documentElement;
    return [t, [...svg.children].map((el) => {
      const path = new Path2D(el.getAttribute("d") || undefined), n = (a) => +el.getAttribute(a);
      if (el.tagName === "circle") path.arc(n("cx"), n("cy"), n("r"), 0, 2 * Math.PI);
      return [path, n("stroke-width") || 2];
    })];
  }));

  function drawIcon(key) {
    const [, vehicle, kind, list, problems] = key.split("|");
    const reserved = list ? list.split(",") : [];
    const c = document.createElement("canvas");
    c.width = c.height = SIZE * RATIO;
    const g = c.getContext("2d");
    g.scale(RATIO, RATIO);
    const m = SIZE / 2, r = 10.5, ring = 3;
    const disc = (x, y, radius, color) => { g.beginPath(); g.arc(x, y, radius, 0, 2 * Math.PI); g.fillStyle = color; g.fill(); };
    g.shadowColor = "rgba(16,24,40,.35)"; g.shadowBlur = 2 * RATIO; g.shadowOffsetY = 0.5 * RATIO;
    const square = (radius, corner, color) => { g.beginPath(); g.roundRect(m - radius, m - radius, 2 * radius, 2 * radius, corner); g.fillStyle = color; g.fill(); };
    if (EQUIP[kind]) square(r + 1.5, 6, "#fff"); else disc(m, m, reserved.length ? r + ring + 1.5 : r + 1.5, "#fff");
    g.shadowColor = "transparent";
    if (EQUIP[kind]) square(r, 4.5, EQUIPMENT_COLOR); else disc(m, m, r, KIND[kind].color);
    g.lineWidth = ring;
    reserved.forEach((name, i) => {
      const a = (k) => -Math.PI / 2 + (k * 2 * Math.PI) / reserved.length;
      g.beginPath(); g.arc(m, m, r + ring / 2, a(i), a(i + 1)); g.strokeStyle = RES[name].color; g.stroke();
    });
    const k = 14 / 24;
    g.save();
    g.translate(m - 12 * k, m - 12 * k); g.scale(k, k);
    g.strokeStyle = "#fff"; g.lineCap = g.lineJoin = "round";
    for (const [path, width] of SHAPES[EQUIP[kind] ? kind : vehicle]) { g.lineWidth = width; g.stroke(path); }
    g.restore();
    if (problems) {
      const d = EQUIP[kind] ? r - 1 : (reserved.length ? r + ring : r) * Math.SQRT1_2;
      disc(m + d, m - d, 4.6, "#fff");
      disc(m + d, m - d, 3.4, PROBLEM_COLOR);
    }
    return g.getImageData(0, 0, c.width, c.height);
  }
  map.on("styleimagemissing", (e) => {
    if (e.id.startsWith("pk|") && !map.hasImage(e.id)) map.addImage(e.id, drawIcon(e.id), { pixelRatio: RATIO });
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
    const layers = CLICKABLE.filter((id) => map.getLayer(id));
    const found = layers.length ? map.queryRenderedFeatures([[x - around, y - around], [x + around, y + around]], { layers }) : [];
    return layers.map((id) => found.find((f) => f.layer.id === id)).find(Boolean);
  }
  map.on("mousemove", (e) => { map.getCanvas().style.cursor = hit(e.point) ? "pointer" : ""; });
  map.on("click", (e) => {
    let f = hit(e.point);
    if (!f || f.layer.id === "lots") f = hit(e.point, HOVER.matches ? 2 : 8) || f; // i posti sono piccoli, specie con il dito
    if (f) openPopup(f.properties.id, UI.pointOf(f));
  });
  map.once("style.load", openFromAddress);
  map.on("moveend", () => {
    const c = map.getCenter();
    localStorage.setItem("pk-view", JSON.stringify({ center: [c.lng, c.lat], zoom: map.getZoom() }));
    update();
  });

  // ---------------------------------------------------------------- dati per tile
  // La vista è divisa in tile (schema web mercator). Ogni tile viene scaricata
  // una sola volta e tenuta in cache: spostando la mappa si scaricano solo le
  // aree mancanti. Se una tile a zoom più basso contiene già tutti i punti
  // (non aggregati), viene riusata per gli zoom più alti senza nuove richieste.
  const MIN_TZ = 3, MAX_TZ = 15;
  const POINTS_FROM_TZ = 13; // sotto questo zoom si mostrano sempre aggregati
  const SHAPES_FROM_TZ = 15; // da questo zoom si scaricano anche le aree
  const TILE_LIMIT = 4000;   // anche da vicino, oltre questa soglia l'API aggrega
  const GRID = 4;            // celle di aggregazione per lato di tile
  const CACHE_MAX = 600;
  const cache = new Map();   // "z/x/y" -> {clustered, features}
  const pending = new Set();
  let generation = null;

  const lon2x = (lon, z) => Math.floor(((lon + 180) / 360) * 2 ** z);
  const lat2y = (lat, z) => {
    const r = (Math.max(-85, Math.min(85, lat)) * Math.PI) / 180;
    return Math.floor(((1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2) * 2 ** z);
  };
  const x2lon = (x, z) => (x / 2 ** z) * 360 - 180;
  const y2lat = (y, z) => (Math.atan(Math.sinh(Math.PI * (1 - (2 * y) / 2 ** z))) * 180) / Math.PI;
  const tileBbox = (z, x, y) => [x2lon(x, z), y2lat(y + 1, z), x2lon(x + 1, z), y2lat(y, z)];

  function visibleTiles() {
    const z = Math.max(MIN_TZ, Math.min(MAX_TZ, Math.floor(map.getZoom())));
    const b = map.getBounds();
    const x0 = lon2x(Math.max(-180, b.getWest()), z), x1 = lon2x(Math.min(179.999, b.getEast()), z);
    const y0 = lat2y(b.getNorth(), z), y1 = lat2y(b.getSouth(), z);
    const tiles = [];
    for (let x = x0; x <= x1; x++) for (let y = y0; y <= y1; y++) tiles.push([z, x, y]);
    return tiles;
  }

  // Tile in cache per questa posizione: la tile stessa o un antenato con tutti i punti.
  function cached(z, x, y) {
    const own = cache.get(`${z}/${x}/${y}`);
    if (own) return own;
    for (let dz = 1; z - dz >= MIN_TZ; dz++) {
      const anc = cache.get(`${z - dz}/${x >> dz}/${y >> dz}`);
      if (anc && !anc.clustered) return anc;
    }
    return null;
  }

  // Alla tile basta un antenato con tutti i punti, ma da vicino servono anche le aree.
  const complete = (z, x, y) => (z >= SHAPES_FROM_TZ ? cache.has(`${z}/${x}/${y}`) : !!cached(z, x, y));

  function remember(key, value) {
    cache.delete(key);
    cache.set(key, value);
    while (cache.size > CACHE_MAX) cache.delete(cache.keys().next().value);
  }

  async function fetchTile(z, x, y) {
    const key = `${z}/${x}/${y}`;
    if (pending.has(key)) return;
    pending.add(key);
    try {
      const q = new URLSearchParams({ bbox: tileBbox(z, x, y).map((v) => v.toFixed(6)).join(","),
                                      limit: String(z >= POINTS_FROM_TZ ? TILE_LIMIT : 1), grid: String(GRID),
                                      ...(z >= SHAPES_FROM_TZ && { shapes: "yes" }) });
      const fc = await UI.getJSON(`${API}/v1/parkings?${q}`);
      if (generation !== null && fc.generation !== generation) cache.clear(); // nuovi dati sul server
      generation = fc.generation;
      remember(key, { clustered: !!fc.clustered, features: fc.features });
    } catch (err) {
      console.error(key, err);
      failure = err;
    } finally {
      pending.delete(key);
    }
  }

  let loads = 0, failure = null;
  async function update() {
    const missing = visibleTiles().filter(([z, x, y]) => !complete(z, x, y));
    render();
    if (!missing.length) return;
    const loading = document.getElementById("loading");
    loading.hidden = false;
    if (loads++ === 0) failure = null;
    // Al massimo 6 richieste in parallelo.
    await Promise.all(Array.from({ length: Math.min(6, missing.length) }, async () => {
      while (missing.length) {
        await fetchTile(...missing.shift());
        render();
      }
    }));
    if (--loads > 0) return;
    loading.hidden = true;
    // Senza questo avviso una mappa vuota sembrerebbe un posto senza parcheggi.
    UI.dataError(failure, () => { update(); loadStatus(); loadStats(); });
  }

  // ---------------------------------------------------------------- disegno
  const markers = new Map(); // firma dell'aggregato -> marker HTML
  let hoverPopup = null;
  const STATE = { problems: "yes", notes: "note" };
  // "tipo|riservati|veicolo|esito dei controlli", e "|spaces" per i parcheggi con i posti disegnati.
  const parseCombo = (key) => {
    const [kind, list, vehicle, state, spaces] = key.split("|");
    return { kind, reserved: list ? list.split(",") : [], vehicle, state: STATE[state] || "no", spaces: !!spaces };
  };

  let listed = [], onlyClusters = false; // oggetti singoli visibili, per l'elenco

  function render() {
    const seen = new Set(), used = new Set(), points = [], areas = [], clusters = [];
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
    for (const [z, x, y] of visibleTiles()) {
      const t = cached(z, x, y);
      if (!t || used.has(t)) continue;
      used.add(t);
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
    }
    map.getSource("areas")?.setData({ type: "FeatureCollection", features: areas });
    map.getSource("parkings")?.setData({ type: "FeatureCollection", features: points }); // gli aggregati non aspettano la mappa di base
    renderClusters(clusters);
    updateLegendCounts(counts, lots, spaces);
    onlyClusters = clusters.length > 0 && !listed.length;
    UI.refreshObjects();
    if (clusters.length || (points.length + areas.length && map.getSource("parkings"))) UI.drawn();
  }

  // Un posto ha il colore della categoria a cui è riservato.
  const colorOf = (o) => (EQUIP[o.kind] || (o.kind === "space" && RES[o.reserved[0]]) || KIND[o.kind]).color;

  // Elenco degli oggetti nella vista: la stessa scheda, aperta anche da tastiera.
  const titleOf = ({ vehicle, kind, reserved, capacity }) => (EQUIP[kind] ? EQUIP[kind].one
    : kind === "space" ? (capacity > 1 ? "Posti" : "Posto") + (reserved.length ? (capacity > 1 ? " riservati" : " riservato") : " auto") : vehicle === "car" ? "Parcheggio" : `Parcheggio per ${VEH[vehicle].name.toLowerCase()}`);
  UI.setObjects({
    title: "Parcheggi ed elementi nella vista",
    rows: () => (onlyClusters ? "Avvicinati per vedere i singoli parcheggi" : listed.map((o) => ({
      id: o.id, at: o.at, color: colorOf(o), title: titleOf(o),
      sub: [EQUIP[o.kind] || (o.kind === "space" && !(o.capacity > 1)) ? "" : o.capacity ? `${num(o.capacity)} ${o.capacity === 1 ? "posto" : "posti"}` : KIND[o.kind].name,
        ...o.reserved.map((r) => RES[r].name), o.state === "yes" ? "Con Problemi" : o.state === "note" ? "Solo un Nodo" : ""].filter(Boolean).join(" · "),
    }))),
    open: (row) => openPopup(row.id, row.at),
  });

  const MIN_SPACING = 110; // distanza minima in px tra i centri di due aggregati
  const sumOf = (counts) => Object.values(counts).reduce((a, b) => a + b, 0);
  const pieRadius = (total) => Math.round(21 + 7 * Math.log10(total + 1));

  // Unisce gli aggregati che sullo schermo si sovrapporrebbero, così la mappa
  // resta leggibile a qualsiasi zoom (anche tra tile diverse).
  function mergeOnScreen(clusters) {
    const items = [], drawnOnly = onlySpaces();
    for (const f of clusters) {
      const vehicles = {}, kinds = {}, equipment = {}, reserved = {}, states = {};
      let total = 0, spaces = 0;
      for (const [key, n] of Object.entries(f.properties.counts)) {
        const o = parseCombo(key);
        // Un posto disegnato non è un parcheggio in più.
        if (o.kind === "space" || !passes(drawnOnly && o.spaces ? { ...o, kind: "space" } : o)) continue;
        if (o.spaces && enabled.has("k:space")) spaces += n;
        const own = EQUIP[o.kind] ? equipment : kinds;
        own[o.kind] = (own[o.kind] || 0) + n;
        if (own === kinds) vehicles[o.vehicle] = (vehicles[o.vehicle] || 0) + n;
        for (const r of o.reserved) reserved[r] = (reserved[r] || 0) + n;
        states[o.state] = (states[o.state] || 0) + n;
        total += n;
      }
      if (!total) continue;
      const [lon, lat] = f.geometry.coordinates;
      const pt = map.project([lon, lat]);
      items.push({ lon, lat, x: pt.x, y: pt.y, vehicles, kinds, equipment, reserved, states, spaces, total });
    }
    items.sort((a, b) => b.total - a.total);
    const kept = [];
    const add = (to, from) => { for (const [t, n] of Object.entries(from)) to[t] = (to[t] || 0) + n; };
    for (const it of items) {
      const host = kept.find((k) => Math.hypot(k.x - it.x, k.y - it.y) <
        Math.max(MIN_SPACING, pieRadius(k.total) + pieRadius(it.total) + 12));
      if (!host) { kept.push(it); continue; }
      const sum = host.total + it.total;
      for (const k of ["lon", "lat", "x", "y"]) host[k] = (host[k] * host.total + it[k] * it.total) / sum;
      add(host.vehicles, it.vehicles);
      add(host.kinds, it.kinds);
      add(host.equipment, it.equipment);
      add(host.reserved, it.reserved);
      add(host.states, it.states);
      host.spaces += it.spaces;
      host.total = sum;
    }
    return kept;
  }

  function renderClusters(clusters) {
    const keep = new Set();
    for (const c of mergeOnScreen(clusters)) {
      const center = [c.lon, c.lat];
      const sig = `${c.lon.toFixed(5)},${c.lat.toFixed(5)}|${JSON.stringify([c.vehicles, c.kinds, c.equipment, c.reserved, c.states, c.spaces])}`;
      keep.add(sig);
      if (markers.has(sig)) continue;
      const el = pieElement(c);
      el.addEventListener("click", (e) => {
        e.stopPropagation();
        hoverPopup?.remove();
        map.easeTo({ center, zoom: Math.min(map.getZoom() + 2, 16) });
      });
      el.addEventListener("pointerenter", (e) => {
        if (e.pointerType !== "mouse" || !HOVER.matches) return; // al tocco: solo ingrandimento
        hoverPopup?.remove();
        hoverPopup = new maplibregl.Popup({ closeButton: false, offset: el.offsetWidth / 2 + 4, className: "pie-popup" })
          .setLngLat(center).setHTML(pieDetails(c)).addTo(map);
      });
      el.addEventListener("pointerleave", () => { hoverPopup?.remove(); hoverPopup = null; });
      markers.set(sig, new maplibregl.Marker({ element: el }).setLngLat(center).addTo(map));
      el.setAttribute("aria-label", pieLabel(c)); // dopo addTo, che mette un'etichetta generica
    }
    for (const [sig, m] of markers) {
      if (keep.has(sig)) continue;
      // Chi usa la tastiera resta sulla mappa quando il suo aggregato si divide.
      if (m.getElement() === document.activeElement) map.getCanvas().focus({ preventScroll: true });
      m.remove();
      markers.delete(sig);
    }
  }

  // Grafico ad anelli concentrici con il totale al centro: esterno = capienza e altri elementi,
  // centrale = quota degli oggetti con i singoli posti disegnati e con ciascuna categoria di posti riservati,
  // interno = quota degli oggetti con problemi o solo su un nodo. Le misure sono quelle degli altri siti.
  function ring(r, outer, inner, parts, total) {
    let angle = -Math.PI / 2, out = "";
    const p = (rad, a) => `${(r + rad * Math.cos(a)).toFixed(2)} ${(r + rad * Math.sin(a)).toFixed(2)}`;
    for (const [color, n] of parts) {
      const frac = n / total;
      if (frac <= 0) continue;
      if (frac >= 0.9999) {
        out += `<circle cx="${r}" cy="${r}" r="${(outer + inner) / 2}" fill="none" stroke="${color}" stroke-width="${outer - inner}"/>`;
        break;
      }
      const a1 = angle + frac * 2 * Math.PI, large = frac > 0.5 ? 1 : 0;
      out += `<path d="M ${p(outer, angle)} A ${outer} ${outer} 0 ${large} 1 ${p(outer, a1)} L ${p(inner, a1)} A ${inner} ${inner} 0 ${large} 0 ${p(inner, angle)} Z" fill="${color}"/>`;
      angle = a1;
    }
    return out;
  }

  function pieElement(c) {
    const r = pieRadius(c.total);
    const r1 = r * 0.74, r2 = r * 0.56, r3 = r * 0.47; // limiti degli anelli
    const track = (outer, inner) => `<circle cx="${r}" cy="${r}" r="${(outer + inner) / 2}" class="track" stroke-width="${outer - inner}"/>`;
    const sum = c.spaces + sumOf(c.reserved);
    const size = r * 2;
    const el = document.createElement("button");
    el.type = "button";
    el.className = "pie";
    el.innerHTML = `<svg width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">
      <circle cx="${r}" cy="${r}" r="${r}" class="bg"/>
      ${ring(r, r, r1 + 1, [...KINDS.map(([t, color]) => [color, c.kinds[t] || 0]), [EQUIPMENT_COLOR, sumOf(c.equipment)]], c.total)}
      ${ring(r, r1, r2 + 1, [[SPACES[1], c.spaces], ...RESERVED.map(([t, color]) => [color, c.reserved[t] || 0])], Math.max(c.total, sum))}
      ${track(r2, r3)}${ring(r, r2, r3, [[PROBLEM_COLOR, c.states.yes || 0], [NOTE_COLOR, c.states.note || 0]], c.total)}
      <text x="50%" y="50%" text-anchor="middle" dominant-baseline="central" font-size="${Math.max(10, Math.round(r3 * 0.68))}">${num(c.total)}</text></svg>`;
    return el;
  }

  // Lo stesso contenuto in una frase, per chi usa la tastiera o un lettore di schermo.
  const pieLabel = (c) => `${num(c.total)} tra parcheggi e altri elementi, ${num(c.kinds.none || 0)} parcheggi senza capienza, ${num(c.spaces)} con i posti disegnati, ${
    num(c.states.yes || 0)} oggetti con problemi: ingrandisci`;

  function pieDetails(c) {
    const { yes, note } = c.states, others = sumOf(c.equipment);
    const row = (sw, name, n) => `<tr><td>${sw}${name}</td><td class="n">${PCT.format(n / c.total)}</td><td class="n">${num(n)}</td></tr>`;
    const rows = (defs, counts, sw) => defs.filter(([t]) => counts[t]).map(([t, v, name]) => row(sw(v), name, counts[t])).join("");
    const dot = (color) => `<span class="sw" style="background:${color}"></span>`;
    const ringRows = (name, body) => (body ? `<tr class="ring-name"><td colspan="3">${name}</td></tr>${body}` : "");
    const groups = [
      rows(VEHICLES, c.vehicles, glyph),
      ringRows("Anello Esterno", rows(KINDS, c.kinds, dot) + (others ? row(dot(EQUIPMENT_COLOR), "Altri Elementi", others) : "")),
      ringRows("Anello Medio", (c.spaces ? row(dot(SPACES[1]), SPACES[2], c.spaces) : "") + rows(RESERVED, c.reserved, (color) => `<span class="sw ring" style="border-color:${color}"></span>`)),
      ringRows("Anello Interno", (yes ? row(dot(PROBLEM_COLOR), "Con Problemi", yes) : "") + (note ? row(dot(NOTE_COLOR), "Solo un Nodo", note) : "")),
    ];
    return `<div class="pie-details"><b>${num(c.total)} tra parcheggi e altri elementi</b>
      <table>${groups.join("")}</table>
      <div class="hint">Clic per ingrandire</div></div>`;
  }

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

  const CHANGESET = { comment: "Parcheggi", hashtags: "#parcheggi" };
  const JOSM = "http://127.0.0.1:8111";
  document.addEventListener("click", async (e) => {
    const b = e.target.closest("[data-josm]");
    if (!b) return;
    const { lat, lon, select } = JSON.parse(b.dataset.josm), d = 0.0008;
    const q = new URLSearchParams({ left: (lon - d).toFixed(6), right: (lon + d).toFixed(6), bottom: (lat - d).toFixed(6),
      top: (lat + d).toFixed(6), select, changeset_comment: CHANGESET.comment, changeset_hashtags: CHANGESET.hashtags });
    try {
      await fetch(`${JOSM}/load_and_zoom?${q}`, { mode: "no-cors" });
      flash(b, "Inviato a JOSM ✓");
    } catch (err) {
      flash(b, "JOSM non risponde (controllo remoto attivo?)");
    }
  });

  const showShape = (geometry) => map.getSource("shape")?.setData(geometry ? { type: "Feature", properties: {}, geometry } : empty);

  // Il parcheggio aperto è nell'indirizzo (?r=w123, vedi ui.js), che così si può condividere.
  async function openFromAddress() {
    const id = UI.linkedId;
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
    const idUrl = `https://www.openstreetmap.org/edit?editor=id&${type}=${osmId}#${new URLSearchParams(CHANGESET).toString().replace(/\+/g, "%20")}`;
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
        <a class="ed${incomplete || flags.length || notes.length ? " primary" : ""}" href="${esc(idUrl)}" target="_blank" rel="noopener">${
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
        <div>Mappa aggiornata ai dati OSM del: ${fmtDate(s.current_as_of)}</div>`);
      // Dati nuovi sul server: la mappa si aggiorna senza ricaricare la pagina.
      if (generation !== null && s.data && s.data.generation !== generation) { cache.clear(); generation = null; update(); }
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

  update();
  loadStatus();
  loadStats();
  setInterval(() => { loadStatus(); loadStats(); }, 5 * 60 * 1000);
})();
