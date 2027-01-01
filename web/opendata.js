/* Scheda "Dati Aperti": gli elenchi pubblicati dai comuni (rastrelliere, parcheggi, posti
   per disabili e per moto, parcometri) confrontati con OpenStreetMap. */
window.OpenDataView = function (options) {
  "use strict";

  const { map, API, VEHICLES, EQUIPMENT, OSM_TYPE, idUrl, fmtDate, active, retry, showShape, openInOSM } = options; // da app.js

  const { esc, num } = UI;
  const { glyph, pieRow, pieRing } = ParkingMap;

  // ---------------------------------------------------------------- categorie
  // [chiave, colore, etichetta, descrizione, segno (vedi ui.js)]
  const MATCH = [
    ["near", "#16a34a", "Trovato", "Su OSM c'è un oggetto dello stesso tipo nello stesso punto, o a pochi metri", "near"],
    ["probable", "#0891b2", "Trovato Probabile", "L'oggetto su OSM è più lontano, fino a 30-50 m: può essere un altro", "probable"],
    ["shared", "#065f46", "Raggruppato", "Su OSM un solo oggetto vale per più righe vicine dell'elenco", "shared"],
    ["partial", "#9333ea", "Da Completare", "Su OSM c'è il parcheggio, ma senza indicare i posti per disabili; o solo l'ingresso di un parcheggio", "differs"],
    ["missing", "#dc2626", "Solo Dati Aperti", "Su OSM non c'è nulla di simile lì vicino", "missing"],
    ["osm_only", "#64748b", "Solo OSM", "Su OSM, nella zona coperta da un elenco che non lo riporta: può essere nuovo, o privato", "osm"],
  ];
  const SPACES = [
    ["ok", "#4ade80", "Capienza Uguale", "Stesso numero di posti (fino al 10% di differenza nei parcheggi grandi)"],
    ["missing", "#f59e0b", "Capienza Mancante", "L'elenco dice quanti sono i posti, OSM no"],
    ["conflict", "#e11d48", "Capienza Diversa", "Numeri diversi: può aver ragione uno o l'altro"],
    ["none", "#cbd5e1", "Senza Confronto", "Non trovato su OSM, o senza numero di posti nell'elenco"],
  ];
  const WHEELCHAIR = '<path d="M10 4.500v8h5.500l3 6.500M10 8.500h4.500"/><circle cx="10" cy="3.400" r=".9"/><path d="M7.600 11.500a5 5 0 1 0 6.600 6.300"/>';
  const drawing = Object.fromEntries([...VEHICLES, ...EQUIPMENT].map(([t, paths]) => [t, paths]));
  // [chiave, disegno, colore, etichetta, descrizione, nome di uno solo, tag per aggiungerlo, "nessun..." ]
  const KINDS = [
    ["bicycle", drawing.bicycle, "#2563eb", "Rastrelliere", "Rastrelliere e depositi per biciclette", "Rastrelliera", { amenity: "bicycle_parking" }, "Nessuna rastrelliera"],
    ["car", drawing.car, "#ea580c", "Parcheggi", "Parcheggi per auto. I comuni elencano solo i propri o quelli a pagamento", "Parcheggio", { amenity: "parking" }, "Nessun parcheggio"],
    ["disabled", WHEELCHAIR, "#facc15", "Posti per Disabili", "Posti riservati alle persone con disabilità", "Posto per disabili", { amenity: "parking_space", parking_space: "disabled" }, "Nessun posto per disabili"],
    ["motorcycle", drawing.motorcycle, "#c026d3", "Posti per Moto", "Posti per moto e scooter", "Parcheggio per moto", { amenity: "motorcycle_parking" }, "Nessun parcheggio per moto"],
    ["meter", drawing.payment, "#0f766e", "Parcometri", "Parcometri per il pagamento della sosta", "Parcometro", { amenity: "vending_machine", vending: "parking_tickets" }, "Nessun parcometro"],
  ];
  const MAT = Object.fromEntries(MATCH.map(([t, color, name, desc, mark]) => [t, { color, name, desc, mark }]));
  const SPA = Object.fromEntries(SPACES.map(([t, color, name, desc]) => [t, { color, name, desc }]));
  const KIN = Object.fromEntries(KINDS.map(([t, paths, color, name, desc, one, tags, none]) => [t, { shapes: ParkingMap.shapesOf(paths), color, name, desc, one, tags, none }]));
  const places = (n) => (n === 1 ? "1 posto" : `${num(n)} posti`);

  // ---------------------------------------------------------------- legenda e filtri
  // Chiavi "m:<abbinamento>", "s:<capienza>" e "t:<tipo>": si vede ciò che le ha tutte attive.
  const ALL_KEYS = [...MATCH.map(([t]) => "m:" + t), ...SPACES.map(([t]) => "s:" + t), ...KINDS.map(([t]) => "t:" + t)];
  const STORE = "pk-data-filters";
  let saved = null;
  try { saved = JSON.parse(localStorage.getItem(STORE)); } catch (err) { /* si riparte da tutto */ }
  const enabled = new Set((saved || ALL_KEYS).filter((k) => ALL_KEYS.includes(k)));
  const passes = (match, spaces, kind) => enabled.has("m:" + match) && enabled.has("s:" + spaces) && enabled.has("t:" + kind);
  const TODO = new Set(["m:missing", "m:partial", "s:missing"]); // categorie su cui c'è da lavorare
  const parent = document.getElementById("legend-data"), items = {};
  function group(title, options, prefix, rows) {
    const box = UI.legendGroup(title, { ...options, parent });
    for (const [t, symbol, name, desc] of rows) {
      const key = prefix + t, btn = document.createElement("button");
      btn.type = "button";
      btn.className = TODO.has(key) ? "lg-item act" : "lg-item";
      btn.setAttribute("aria-pressed", String(enabled.has(key)));
      btn.innerHTML = `${symbol}<span class="name">${name}</span><span class="lg-n"></span><span class="tip">${desc}</span>`;
      btn.addEventListener("click", () => {
        enabled.has(key) ? enabled.delete(key) : enabled.add(key);
        btn.setAttribute("aria-pressed", String(enabled.has(key)));
        filtersChanged();
      });
      items[key] = btn;
      box.append(btn);
    }
  }
  function filtersChanged() {
    localStorage.setItem(STORE, JSON.stringify([...enabled]));
    showFiltered();
    render();
  }
  function showAll() {
    ALL_KEYS.forEach((k) => enabled.add(k));
    Object.values(items).forEach((b) => b.setAttribute("aria-pressed", "true"));
    filtersChanged();
  }
  const showFiltered = () => UI.setFiltered(!ALL_KEYS.every((k) => enabled.has(k)), showAll);
  const swatch = (t) => UI.swatch(MAT[t].color, MAT[t].mark), ringOf = (t) => UI.ring(SPA[t].color, t);
  const dot = (color) => `<span class="sw" style="background:${color}"></span>`;
  group("Abbinamento", { ring: "Anello Esterno", scope: "nella vista" }, "m:", MATCH.map(([t, , name, desc]) => [t, swatch(t), name, desc]));
  group("Numero di Posti", { ring: "Anello Medio" }, "s:", SPACES.map(([t, , name, desc]) => [t, ringOf(t), name, desc]));
  group("Tipo", { ring: "Anello Interno" }, "t:", KINDS.map(([t, paths, color, name, desc]) =>
    [t, `<span class="glyph" style="background:${color};color:${UI.textOn(color)}">${glyph(paths)}</span>`, name, desc]));
  const lists = UI.legendGroup("Elenchi dei Comuni", { scope: "su OSM", parent });
  lists.innerHTML = '<div class="muted pad">Caricamento…</div>';

  // ---------------------------------------------------------------- simboli
  // Come nell'altra scheda: un disco con il disegno del tipo, qui del colore dell'abbinamento,
  // e attorno l'anello del numero di posti (intero, aperto o tratteggiato come nella legenda).
  // In alto a destra il segno dell'abbinamento, che si riconosce anche senza i colori.
  const markPath = Object.fromEntries(MATCH.map(([t]) => [t, new Path2D(swatch(t).match(/ d="([^"]+)"/)[1])]));
  const dashes = (n, on) => (color) => Array.from({ length: n }, (_, i) => [color, (i - on / 2) / n, (i + on / 2) / n]);
  const ARCS = { ok: (color) => [[color, 0, 1]], missing: dashes(2, 0.72), conflict: dashes(6, 0.6), none: () => [] };
  function drawIcon(id) {
    const [, match, spaces, kind] = id.split("|"), { color } = MAT[match];
    return ParkingMap.drawSymbol({ color, shapes: KIN[kind].shapes, arcs: ARCS[spaces](SPA[spaces].color), badge(g, disc, x, y) {
      disc(x, y, 6, "#fff");
      disc(x, y, 5, color);
      g.save();
      g.translate(x - 4.2, y - 4.2); g.scale(0.7, 0.7);
      g.strokeStyle = "#fff"; g.lineWidth = 2; g.lineCap = g.lineJoin = "round";
      g.stroke(markPath[match]);
      g.restore();
    } });
  }
  map.on("styleimagemissing", ({ id }) => {
    if (id.startsWith("od|") && !map.hasImage(id)) map.addImage(id, drawIcon(id), { pixelRatio: ParkingMap.RATIO });
  });

  // ---------------------------------------------------------------- livelli
  const SOURCES = ["od-links", "od-osm", "od-points"];
  const collection = (features) => ({ type: "FeatureCollection", features });
  map.on("style.load", () => {
    if (map.getSource("od-points")) return;
    for (const id of SOURCES) map.addSource(id, { type: "geojson", data: collection([]) });
    const byZoom = (...stops) => ["interpolate", ["linear"], ["zoom"], ...stops];
    // Linea dalla posizione dell'elenco all'oggetto OSM, che è il cerchio bianco.
    map.addLayer({ id: "od-links", type: "line", source: "od-links", minzoom: 15, layout: { "line-cap": "round" },
      paint: { "line-color": ["get", "color"], "line-width": byZoom(15, 1.5, 19, 3) } });
    map.addLayer({ id: "od-osm", type: "circle", source: "od-osm", minzoom: 15,
      paint: { "circle-color": "#fff", "circle-radius": byZoom(15, 2, 19, 5.5), "circle-stroke-width": byZoom(15, 1.2, 19, 2.5), "circle-stroke-color": ["get", "color"] } });
    map.addLayer({ id: "od-points", type: "symbol", source: "od-points",
      layout: { "icon-image": ["get", "icon"], "icon-allow-overlap": true, "icon-ignore-placement": true,
                "icon-size": byZoom(11, 0.42, 14, 0.62, 17, 0.96), "symbol-sort-key": ["get", "order"] } });
    render();
  });

  // ---------------------------------------------------------------- dati e disegno
  const POINTS_FROM_TZ = 13;
  const data = ParkingMap.tiles(map, { url: `${API}/v1/places`, pointsFrom: POINTS_FROM_TZ, draw: render, active, retry });
  const ORDER = { missing: 2, partial: 1 }; // sopra ciò che manca
  let listed = [], onlyClusters = false;

  const drawClusters = ParkingMap.clusterLayer(map, {
    count(counts) {
      const c = { total: 0, match: {}, spaces: {}, kinds: {} };
      for (const [key, n] of Object.entries(counts)) {
        const [match, spaces, kind] = key.split("|");
        if (!passes(match, spaces, kind)) continue;
        c.total += n;
        for (const [to, t] of [[c.match, match], [c.spaces, spaces], [c.kinds, kind]]) to[t] = (to[t] || 0) + n;
      }
      return c;
    },
    element: (c) => ParkingMap.pie(c.total, {
      outer: MATCH.map(([t, color]) => [color, c.match[t] || 0]),
      middle: SPACES.map(([t, color]) => [t === "none" ? "var(--line)" : color, c.spaces[t] || 0]),
      inner: KINDS.map(([t, , color]) => [color, c.kinds[t] || 0]),
    }),
    label: (c) => `${num(c.total)} tra dati aperti e oggetti OSM, ${num(c.match.missing || 0)} mancano su OSM: ingrandisci`,
    details(c) {
      const rows = (defs, counts, symbol, name) => defs.filter(([t]) => counts[t]).map(([t]) => pieRow(symbol(t), name(t), counts[t], c.total)).join("");
      return `<b>${num(c.total)} tra dati aperti e oggetti OSM</b><table>
        ${pieRing("Anello Esterno: Abbinamento", rows(MATCH, c.match, swatch, (t) => MAT[t].name))}
        ${pieRing("Anello Medio: Numero di Posti", rows(SPACES, c.spaces, ringOf, (t) => SPA[t].name))}
        ${pieRing("Anello Interno: Tipo", rows(KINDS, c.kinds, (t) => dot(KIN[t].color), (t) => KIN[t].name))}</table>`;
    },
  });

  function draw(links, ends, points, clusters) {
    [links, ends, points].forEach((features, i) => map.getSource(SOURCES[i])?.setData(collection(features)));
    drawClusters(clusters);
  }

  function render() {
    if (!active()) return;
    const seen = new Set(), links = [], ends = [], points = [], clusters = [], tally = {};
    const [w, s, e, n] = map.getBounds().toArray().flat();
    let total = 0;
    const count = (match, spaces, kind, k) => {
      total += k;
      for (const key of ["m:" + match, "s:" + spaces, "t:" + kind]) tally[key] = (tally[key] || 0) + k;
    };
    listed = [];
    data.each((t) => {
      for (const f of t.features) {
        const p = f.properties, at = f.geometry.coordinates;
        const inView = at[0] >= w && at[0] <= e && at[1] >= s && at[1] <= n;
        if (t.clustered) {
          if (inView) for (const [key, k] of Object.entries(p.counts)) count(...key.split("|"), k);
          clusters.push(f);
          continue;
        }
        if (seen.has(p.id)) continue;
        seen.add(p.id);
        if (inView) count(p.match, p.spaces, p.kind, 1);
        if (!passes(p.match, p.spaces, p.kind)) continue;
        if (inView) listed.push({ ...p, at });
        const { color } = MAT[p.match], point = (coordinates, properties) =>
          ({ type: "Feature", geometry: { type: "Point", coordinates }, properties: { id: p.id, lon: at[0], lat: at[1], color, ...properties } });
        points.push(point(at, { icon: `od|${p.match}|${p.spaces}|${p.kind}`, order: ORDER[p.match] || 0 }));
        if (!p.osm) continue;
        links.push({ type: "Feature", geometry: { type: "LineString", coordinates: [at, p.osm] }, properties: { color } });
        ends.push(point(p.osm));
      }
    });
    draw(links, ends, points, clusters);
    for (const key of ALL_KEYS) items[key].querySelector(".lg-n").textContent = total ? num(tally[key] || 0) : "";
    onlyClusters = clusters.length > 0 && !listed.length;
    UI.refreshObjects();
    if (clusters.length || (points.length && map.getSource("od-points")) || loaded) UI.drawn();
  }

  const spacesText = (p) => [p.capacity && `${places(p.capacity)} nell'elenco`, p.match !== "osm_only" && p.spaces !== "none" && (p.osm_capacity != null ? `${num(p.osm_capacity)} su OSM` : SPA.missing.name)]
    .filter(Boolean).join(" · ");
  const objects = {
    title: "Dati aperti nella vista",
    rows: () => (onlyClusters ? "Avvicinati per vedere i singoli posti" : listed.map((p) => ({
      id: p.id, at: p.at, color: MAT[p.match].color, mark: MAT[p.match].mark, title: p.name || KIN[p.kind].one,
      sub: [p.name && KIN[p.kind].one, MAT[p.match].name, spacesText(p)].filter(Boolean).join(" · "),
    }))),
    open: (row) => open(row.id, row.at),
  };

  // ---------------------------------------------------------------- elenchi dei comuni
  // Un clic porta alla città e mostra solo quel tipo. La percentuale è quanto dell'elenco è su OSM.
  let loaded = null;
  const percent = (d) => (d.found < d.total ? Math.min(99, Math.round((100 * d.found) / d.total)) : 100);
  async function loadDatasets() {
    try {
      loaded = (await UI.getJSON(`${API}/v1/datasets`)).datasets;
    } catch (err) {
      if (!loaded) lists.innerHTML = '<div class="muted pad">Elenchi non disponibili</div>';
      return;
    }
    const towns = Map.groupBy ? Map.groupBy(loaded, (d) => d.town) : loaded.reduce((m, d) => m.set(d.town, [...(m.get(d.town) || []), d]), new Map());
    const open = new Set([...lists.querySelectorAll("details[open]")].map((el) => el.dataset.town));
    const sums = [...towns].map(([town, all]) => {
      const list = all.filter((d) => d.total), sum = (k) => list.reduce((a, d) => a + d[k], 0);
      return { town, list, found: sum("found"), total: sum("total") };
    }).filter((t) => t.total).sort((a, b) => a.town.localeCompare(b.town, "it"));
    lists.innerHTML = sums.map(({ town, list, ...t }) => `<details class="town" data-town="${esc(town)}"${open.has(town) ? " open" : ""}>
      <summary><span class="chev"></span><span class="name">${esc(town)}</span><span class="lg-n">${percent(t)}%</span></summary>
      ${list.map((d) => `<button type="button" class="lg-item" data-key="${esc(d.key)}"><span class="name">${esc(d.title)}</span><span class="lg-n">${percent(d)}%</span>
        <span class="tip">${num(d.found)} su ${num(d.total)} sono su OSM${d.counts.osm_only ? `, e ${num(d.counts.osm_only)} solo su OSM` : ""}. ${esc(d.publisher)}, ${esc(d.licence.name)}${d.as_of ? `, dati: ${esc(d.as_of)}` : ""}</span></button>`).join("")}</details>`).join("")
      || '<div class="muted pad">Gli elenchi si stanno ancora leggendo</div>';
    // Le licenze chiedono di citare ogni ente.
    const sources = document.getElementById("sources");
    sources.innerHTML = `<summary>Fonti dei dati aperti</summary><ul>${[...new Set(loaded.map((d) => d.publisher))].sort((a, b) => a.localeCompare(b, "it")).map((p) =>
      `<li>${esc(p)}: ${loaded.filter((d) => d.publisher === p).map((d) =>
        `<a href="${esc(d.page)}" target="_blank" rel="noopener">${esc(d.title)}</a> (${esc(d.licence.name)})`).join(", ")}</li>`).join("")}</ul>`;
    sources.hidden = false;
    if (active()) { showCompleteness(); render(); }
  }
  lists.addEventListener("click", (e) => {
    const b = e.target.closest("[data-key]");
    const d = b && loaded.find((x) => x.key === b.dataset.key);
    if (!d) return;
    // Si vede solo il tipo scelto: nelle città con più elenchi gli altri lo coprirebbero.
    for (const [t] of KINDS) {
      if (t === d.kind) enabled.add("t:" + t); else enabled.delete("t:" + t);
      items["t:" + t].setAttribute("aria-pressed", String(t === d.kind));
    }
    filtersChanged();
    UI.closeDetails();
    map.fitBounds([d.bbox.slice(0, 2), d.bbox.slice(2)], { padding: 40, maxZoom: 15 });
  });
  function showCompleteness() {
    const sum = (k) => (loaded || []).reduce((a, d) => a + (d[k] || 0), 0);
    UI.setCompleteness(sum("found"), sum("total"), "dei dati aperti è su OSM");
  }

  // ---------------------------------------------------------------- dettagli
  const meters = (m) => (m < 1 ? "nello stesso punto" : `a ${num(Math.round(m))} m`);
  function explain(p) {
    const k = KIN[p.kind], o = p.osm;
    switch (p.match) {
      case "missing": return `${k.none} su OSM qui vicino.`;
      case "partial": return p.kind === "disabled" ? "Su OSM qui c'è un parcheggio, ma non dice se ha posti per disabili." : "Su OSM c'è solo l'ingresso di un parcheggio, non il parcheggio.";
      case "osm_only": return `È su OSM, ma non nell'elenco: ${p.dataset.title}, ${p.dataset.publisher}.`;
      case "shared": return `Su OSM un solo oggetto vale per questo e per ${o?.other_places === 1 ? "un'altra riga" : `altre ${num(o?.other_places || 0)} righe`} dell'elenco.`;
      default: return o ? `L'oggetto su OSM è ${meters(o.distance_m)}.` : "L'oggetto trovato su OSM non c'è più.";
    }
  }

  async function open(id, lngLat) {
    const popup = UI.openDetails(lngLat, () => showShape(null), id);
    try {
      const d = await UI.getJSON(`${API}/v1/places/${encodeURIComponent(id)}`);
      if (popup.isOpen()) { showShape(d.properties.osm?.shape); popup.setHTML(details(d)); }
    } catch (err) {
      popup.setHTML(`<div class="popup"><h2>Dettagli Non Disponibili</h2>${err.status === 404 ? "Questo posto non è più nell'elenco." : esc(UI.errorText(err))}</div>`);
    }
  }

  // I tag per OSM dicono solo che cosa c'è. Il numero di posti si copia dove la licenza lo consente.
  function details(d) {
    const p = d.properties, k = KIN[p.kind], o = p.osm, src = p.dataset, [lon, lat] = d.geometry.coordinates;
    const extra = p.match === "osm_only", compared = p.spaces !== "none";
    const own = o && Number(o.tags[p.kind === "disabled" && o.tags.amenity !== "parking_space" ? "capacity:disabled" : "capacity"]);
    const sumOfNear = !extra && compared && o.capacity > (own || 1); // vedi assign() nel backend
    const fact = (name, value) => `<tr><th>${esc(name)}</th><td>${esc(value)}</td></tr>`;
    const attr = (v) => esc(JSON.stringify(v));
    const editors = [];
    if (o) {
      const type = OSM_TYPE[o.id[0]], osmId = o.id.slice(1), todo = p.match === "partial" || p.spaces === "missing" || p.spaces === "conflict";
      editors.push(`<a class="ed${todo ? " primary" : ""}" href="${esc(idUrl(`&${type}=${osmId}`))}" target="_blank" rel="noopener">Modifica in iD</a>`,
        `<button type="button" class="ed" data-josm="${attr({ lat: o.point[1], lon: o.point[0], select: type + osmId })}">Apri in JOSM</button>`,
        `<button type="button" class="ed" data-osm="${esc(o.id)}" data-at="${attr(o.point)}">Vedi in Parcheggi OSM</button>`);
    } else if (!extra) {
      const tags = Object.entries({ ...k.tags, ...(src.licence.osm_compatible && p.capacity && !p.mixed && p.kind !== "meter" && { capacity: p.capacity }) }).map(([key, v]) => `${key}=${v}`);
      editors.push(`<button type="button" class="ed primary" data-copy="${esc(tags.join("\n"))}" data-open="${esc(idUrl("", { map: `20/${lat}/${lon}` }))}"
          title="Apre iD sul punto e copia i tag: aggiungi un punto e incollali nella vista testo dei tag">Aggiungi in iD</button>`,
        `<button type="button" class="ed" data-josm="${attr({ lat, lon, tags: tags.join("|") })}">Aggiungi in JOSM</button>`);
    }
    return `<div class="popup">
      <h2>${esc(p.name || p.address || o?.tags.name || k.one)}</h2>
      <div class="addr">${esc([p.name || p.address || o?.tags.name ? k.one : "", p.name ? p.address : "", src.town].filter(Boolean).join(", "))}</div>
      <div class="badges">${UI.badge(MAT[p.match].name, MAT[p.match].color, MAT[p.match].desc)}${compared ? UI.badge(SPA[p.spaces].name, SPA[p.spaces].color, SPA[p.spaces].desc) : ""}</div>
      <div>${esc(explain(p))}</div>
      ${p.capacity || (o && o.capacity != null) ? `<table class="compare"><tr><th></th><th scope="col">Elenco</th><th scope="col">OSM</th></tr>
        <tr><th scope="row">Posti</th><td>${p.capacity ? num(p.capacity) : "—"}</td><td>${o?.capacity != null ? num(o.capacity) : "—"}</td></tr></table>` : ""}
      ${compared && o.other_places ? '<div class="muted small-note">Su OSM il numero si riferisce a tutte le righe vicine insieme.</div>' : ""}
      ${sumOfNear ? '<div class="muted small-note">Su OSM è la somma di più oggetti vicini.</div>' : ""}
      ${p.mixed ? '<div class="muted small-note">Posti condivisi tra biciclette e moto: il numero non si confronta con OSM.</div>' : ""}
      ${p.facts.length ? `<table class="facts">${p.facts.map(([name, v]) => fact(name, v)).join("")}</table>` : ""}
      <div class="links">${o ? `<a href="${esc(o.url)}" target="_blank" rel="noopener">OSM ${OSM_TYPE[o.id[0]]}/${esc(o.id.slice(1))}</a>` : ""}</div>
      ${editors.length ? `<div class="editors">${editors.join("")}</div>` : ""}
      ${!extra && (p.match === "missing" || p.match === "partial" || p.spaces === "missing" || p.spaces === "conflict") ? `<div class="problems notes">${src.licence.osm_compatible
        ? "La licenza dell'elenco permette di usarlo per OSM. Controlla comunque con le foto aeree o sul posto."
        : `La licenza dell'elenco (${esc(src.licence.name)}) non basta per copiarne i dati su OSM: usalo per sapere dove guardare, poi verifica con le foto aeree o sul posto.`}</div>` : ""}
      ${o ? UI.tagsTable(o.tags) : ""}
      <div class="muted small-note">Elenco: <a href="${esc(src.page)}" target="_blank" rel="noopener">${esc(src.title)}</a>, ${esc(src.publisher)}
        (<a href="${esc(src.licence.url)}" target="_blank" rel="noopener">${esc(src.licence.name)}</a>)${src.as_of ? `. Dati: ${esc(src.as_of)}, non più aggiornati` : ""}</div>
      ${o?.edited_at ? `<div class="muted small-note">Ultima modifica su OSM: ${fmtDate(o.edited_at)}</div>` : ""}
    </div>`;
  }
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-osm]");
    if (b) openInOSM(b.dataset.osm, JSON.parse(b.dataset.at));
  });

  return {
    CLICKABLE: ["od-points", "od-osm"],
    open, loadDatasets,
    update: data.update,
    refresh: data.refresh,
    clear: () => draw([], [], [], []),
    show() { showFiltered(); showCompleteness(); UI.setObjects(objects); },
    // Un posto dell'elenco nell'indirizzo: ?r=elenco:riga.
    owns: (id) => /^[a-z-]+:./.test(id || ""),
    async openLinked(id) {
      try {
        const { geometry: { coordinates: at } } = await UI.getJSON(`${API}/v1/places/${encodeURIComponent(id)}`);
        if (map.getZoom() < POINTS_FROM_TZ || !map.getBounds().contains(at)) map.jumpTo({ center: at, zoom: 18 });
        open(id, at);
      } catch (err) {
        UI.notice(err.status === 404 ? "Il posto del link non è più nell'elenco" : UI.errorText(err), "Chiudi", () => UI.notice());
      }
    },
  };
};
