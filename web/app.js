/* Parcheggi: capienza e posti riservati dei parcheggi di OpenStreetMap in Italia.
   Plain JS + MapLibre, nessun passaggio di build. */
(function () {
  "use strict";

  const { esc, HOVER, flash } = UI; // interfaccia comune (ui.js)

  const cfg = window.PARKING_CONFIG;
  const params = new URLSearchParams(location.search);
  const API = (params.get("api") || cfg.apiUrl).replace(/\/$/, "");

  // Ogni oggetto ha un tipo (quanto è completa la capienza) e zero o più
  // categorie di posti riservati.
  // [chiave, colore, etichetta, descrizione]
  const KINDS = [
    ["capacity", "#008cff", "Capienza Indicata", "Parcheggi con il numero totale di posti (capacity)"],
    ["partial", "#4a4a4a", "Capienza Parziale", "Parcheggi con capacity:* solo per alcune categorie, senza il totale"],
    ["none", "#bdbdbd", "Senza Capienza", "Parcheggi senza alcuna informazione sui posti"],
    ["space", "#7c4dff", "Posto Singolo", "Un singolo posto riservato disegnato su OSM (amenity=parking_space)"],
  ];
  const RESERVED = [
    ["disabled", "#ffc519", "Disabili", "Posti per persone con disabilità", "♿"],
    ["parent", "#d600d6", "Famiglie", "Posti per genitori con bambini", "👶"],
    ["charging", "#0ab407", "Ricarica", "Posti per la ricarica dei veicoli elettrici", "⚡"],
    ["woman", "#ff61dd", "Donne", "Posti riservati alle donne", "♀"],
    ["man", "#00bcd4", "Uomini", "Posti riservati agli uomini", "♂"],
    ["emergency", "#f02d1f", "Emergenza", "Posti per i mezzi di emergenza", "🚨"],
    ["other", "#8d6e63", "Altre Categorie", "Altri tag capacity:*, per esempio capacity:hgv", "•"],
  ];
  const NO_RESERVED = ["no_reserved", "#e2e8f0", "Nessuno Indicato", "Nessun posto riservato indicato su OSM"];
  const KIND = Object.fromEntries(KINDS.map(([t, color, name, desc]) => [t, { color, name, desc }]));
  const RES = Object.fromEntries(RESERVED.map(([t, color, name, desc, symbol]) => [t, { color, name, desc, symbol }]));
  const OSM_TYPE = { n: "node", w: "way", r: "relation" };
  const NUM = new Intl.NumberFormat("it-IT");
  const PCT = new Intl.NumberFormat("it-IT", { style: "percent", maximumFractionDigits: 1 });
  const DATE_FMT = new Intl.DateTimeFormat("it-IT", { dateStyle: "medium", timeStyle: "short", timeZone: "Europe/Rome" });
  const fmtDate = (iso) => (iso && !isNaN(new Date(iso)) ? DATE_FMT.format(new Date(iso)) : "n/d");
  function readJSON(key) { try { return JSON.parse(localStorage.getItem(key)); } catch (err) { return null; } }

  // Filtri: chiavi "k:<tipo>" e "r:<riservati>". Un oggetto è visibile se il suo
  // tipo è attivo e lo è almeno una delle sue categorie di posti riservati.
  const ALL_KEYS = [...KINDS.map(([t]) => "k:" + t), ...RESERVED.map(([t]) => "r:" + t), "r:no_reserved"];
  const enabled = new Set((readJSON("pk-filters") || ALL_KEYS).filter((k) => ALL_KEYS.includes(k)));
  const passes = (kind, reserved) => enabled.has("k:" + kind)
    && (reserved.length ? reserved.some((r) => enabled.has("r:" + r)) : enabled.has("r:no_reserved"));

  // ---------------------------------------------------------------- legenda
  // Clic sul nome: mostra/nasconde la categoria (simbolo sbiadito se nascosta).
  // Al passaggio del mouse: descrizione e totale in Italia.
  const legendEl = document.getElementById("legend");
  const legendItems = {};
  function legendGroup(title, prefix, items) {
    const h = document.createElement("div");
    h.className = "lg-title";
    h.textContent = title;
    legendEl.appendChild(h);
    for (const [t, color, name, desc] of items) {
      const key = prefix + t;
      const btn = document.createElement("button");
      btn.className = "lg-item";
      btn.type = "button";
      btn.setAttribute("aria-pressed", String(enabled.has(key)));
      btn.innerHTML = `<span class="swatch" style="background:${color}"></span><span class="name">${name}</span>
        <span class="lg-n"></span><span class="tip">${desc}<span class="count"></span></span>`;
      btn.addEventListener("click", () => {
        enabled.has(key) ? enabled.delete(key) : enabled.add(key);
        btn.setAttribute("aria-pressed", String(enabled.has(key)));
        localStorage.setItem("pk-filters", JSON.stringify([...enabled]));
        updateFilteredBadge();
        render(); // i filtri lavorano sui dati già scaricati: nessuna nuova richiesta
      });
      legendItems[key] = btn;
      legendEl.appendChild(btn);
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
  legendGroup("Capienza", "k:", KINDS);
  legendGroup("Posti Riservati", "r:", [...RESERVED, NO_RESERVED]);

  // Percentuale di ogni categoria sugli oggetti nella vista (prima dei filtri).
  function updateLegendShares(byKind, byReserved, total) {
    for (const key of ALL_KEYS) {
      const n = (key[0] === "k" ? byKind : byReserved)[key.slice(2)] || 0;
      const el = legendItems[key].querySelector(".lg-n");
      el.textContent = total ? PCT.format(n / total) : "";
      el.title = total ? `${NUM.format(n)} su ${NUM.format(total)} nella vista` : "";
    }
  }

  // ---------------------------------------------------------------- mappa
  // Senza posizione nell'indirizzo si riparte dall'ultima vista.
  const savedView = readJSON("pk-view");
  const map = UI.createMap(cfg, savedView && { center: savedView.center || cfg.center, zoom: savedView.zoom ?? cfg.zoom });

  // ---------------------------------------------------------------- simboli
  // Un parcheggio è un cerchio con uno spicchio per categoria e, al centro, il
  // simbolo (una categoria) o il numero di categorie. Il colore è più intenso
  // se i posti sono di più. I posti singoli sono cerchi piccoli.
  // Le immagini si disegnano quando servono: chiave "pk|tipo|riservati|intensità".
  const RATIO = 3, SIZE = 32, SPACE_SIZE = 18;
  const strength = (p) => (p.kind !== "capacity" ? 1 : p.capacity >= 100 ? 1 : p.capacity >= 50 ? 0.78 : 0.58);
  const iconKey = (p) => `pk|${p.kind}|${p.reserved.join(",")}|${strength(p)}`;

  function drawIcon(key) {
    const [, kind, list, alpha] = key.split("|");
    const reserved = list ? list.split(",") : [];
    const parts = reserved.map((r) => RES[r]);
    if (kind === "capacity") parts.unshift({ color: KIND.capacity.color, symbol: "P" });
    else if (!parts.length) parts.push({ color: KIND[kind].color, symbol: kind === "none" ? "?" : "P" });
    const size = kind === "space" ? SPACE_SIZE : SIZE;
    const c = document.createElement("canvas");
    c.width = c.height = size * RATIO;
    const g = c.getContext("2d");
    g.scale(RATIO, RATIO);
    const m = size / 2, r = m - 2;
    const disc = (radius, color) => { g.beginPath(); g.arc(m, m, radius, 0, 2 * Math.PI); g.fillStyle = color; g.fill(); };
    g.shadowColor = "rgba(0,0,0,.35)"; g.shadowBlur = 2 * RATIO; g.shadowOffsetY = 0.5 * RATIO;
    disc(r + 1, "#fff");
    g.shadowColor = "transparent";
    g.globalAlpha = +alpha;
    parts.forEach((p, i) => {
      const a = (k) => -Math.PI / 2 + (k * 2 * Math.PI) / parts.length;
      g.beginPath(); g.moveTo(m, m); g.arc(m, m, r, a(i), a(i + 1)); g.closePath();
      g.fillStyle = p.color; g.fill();
    });
    g.globalAlpha = 1;
    g.textAlign = "center"; g.textBaseline = "middle";
    const font = (px) => (g.font = `700 ${px}px system-ui, -apple-system, "Segoe UI", Roboto, "Noto Color Emoji", sans-serif`);
    if (parts.length > 1) {
      disc(r * 0.52, "#fff");
      font(size * 0.34); g.fillStyle = "#1d2330";
      g.fillText(String(parts.length), m, m + 0.5);
    } else {
      font(size * 0.45); g.fillStyle = parts[0] === RES.disabled ? "#1d2330" : "#fff";
      g.fillText(parts[0].symbol, m, m + 0.5);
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
    map.addSource("shape", { type: "geojson", data: empty });
    map.addSource("parkings", { type: "geojson", data: empty });
    // Contorno del parcheggio aperto nel popup.
    map.addLayer({ id: "shape-fill", type: "fill", source: "shape", filter: ["==", ["geometry-type"], "Polygon"],
      paint: { "fill-color": "#2563eb", "fill-opacity": 0.15 } });
    map.addLayer({ id: "shape-line", type: "line", source: "shape", filter: ["!=", ["geometry-type"], "Point"],
      paint: { "line-color": "#2563eb", "line-width": 2.5 } });
    map.addLayer({ id: "parkings", type: "symbol", source: "parkings",
      layout: { "icon-image": ["get", "icon"], "icon-allow-overlap": true, "icon-ignore-placement": true,
                "icon-size": ["interpolate", ["linear"], ["zoom"], 11, 0.5, 14, 0.75, 17, 1],
                // sopra i parcheggi con più informazioni, sotto quelli senza
                "symbol-sort-key": ["get", "order"] } });
    render();
  });
  map.on("mouseenter", "parkings", () => (map.getCanvas().style.cursor = "pointer"));
  map.on("mouseleave", "parkings", () => (map.getCanvas().style.cursor = ""));
  map.on("click", "parkings", (e) => {
    const f = e.features[0];
    openPopup(f.properties.id, UI.pointOf(f));
  });
  map.on("load", update);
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
  const TILE_LIMIT = 1500;   // anche da vicino, oltre questa soglia l'API aggrega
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
                                      limit: String(z >= POINTS_FROM_TZ ? TILE_LIMIT : 1), grid: String(GRID) });
      const res = await fetch(`${API}/v1/parkings?${q}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const fc = await res.json();
      if (generation !== null && fc.generation !== generation) cache.clear(); // nuovi dati sul server
      generation = fc.generation;
      remember(key, { clustered: !!fc.clustered, features: fc.features });
    } catch (err) {
      console.error(key, err);
    } finally {
      pending.delete(key);
    }
  }

  let loads = 0;
  async function update() {
    const missing = visibleTiles().filter(([z, x, y]) => !cached(z, x, y));
    render();
    if (!missing.length) return;
    const loading = document.getElementById("loading");
    loading.hidden = false;
    loads++;
    // Al massimo 6 richieste in parallelo.
    await Promise.all(Array.from({ length: Math.min(6, missing.length) }, async () => {
      while (missing.length) {
        await fetchTile(...missing.shift());
        render();
      }
    }));
    if (--loads === 0) loading.hidden = true;
  }

  // ---------------------------------------------------------------- disegno
  const markers = new Map(); // firma dell'aggregato -> marker HTML
  let hoverPopup = null;
  const parseCombo = (key) => { const [kind, list] = key.split("|"); return [kind, list ? list.split(",") : []]; };

  function render() {
    if (!map.getSource("parkings")) return;
    const seen = new Set(), used = new Set(), points = [], clusters = [];
    const byKind = {}, byReserved = {};
    const [w, s, e, n] = map.getBounds().toArray().flat();
    let total = 0;
    const tally = (kind, reserved, k) => {
      total += k;
      byKind[kind] = (byKind[kind] || 0) + k;
      for (const r of reserved.length ? reserved : ["no_reserved"]) byReserved[r] = (byReserved[r] || 0) + k;
    };
    for (const [z, x, y] of visibleTiles()) {
      const t = cached(z, x, y);
      if (!t || used.has(t)) continue;
      used.add(t);
      for (const f of t.features) {
        const p = f.properties, [lon, lat] = f.geometry.coordinates;
        const inView = lon >= w && lon <= e && lat >= s && lat <= n;
        if (t.clustered) {
          if (inView) for (const [key, k] of Object.entries(p.counts)) tally(...parseCombo(key), k);
          clusters.push(f);
          continue;
        }
        if (seen.has(p.id)) continue;
        seen.add(p.id);
        if (inView) tally(p.kind, p.reserved, 1);
        if (!passes(p.kind, p.reserved)) continue;
        points.push({ type: "Feature", geometry: f.geometry,
          properties: { id: p.id, lon, lat, icon: iconKey(p), order: p.kind === "none" ? 0 : 1 + p.reserved.length } });
      }
    }
    map.getSource("parkings").setData({ type: "FeatureCollection", features: points });
    renderClusters(clusters);
    updateLegendShares(byKind, byReserved, total);
  }

  const MIN_SPACING = 110; // distanza minima in px tra i centri di due aggregati
  const pieRadius = (total) => Math.round(21 + 7 * Math.log10(total + 1));

  // Unisce gli aggregati che sullo schermo si sovrapporrebbero, così la mappa
  // resta leggibile a qualsiasi zoom (anche tra tile diverse).
  function mergeOnScreen(clusters) {
    const items = [];
    for (const f of clusters) {
      const kinds = {}, reserved = {};
      let total = 0;
      for (const [key, n] of Object.entries(f.properties.counts)) {
        const [kind, list] = parseCombo(key);
        if (!passes(kind, list)) continue;
        kinds[kind] = (kinds[kind] || 0) + n;
        for (const r of list) reserved[r] = (reserved[r] || 0) + n;
        total += n;
      }
      if (!total) continue;
      const [lon, lat] = f.geometry.coordinates;
      const pt = map.project([lon, lat]);
      items.push({ lon, lat, x: pt.x, y: pt.y, kinds, reserved, total });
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
      add(host.kinds, it.kinds);
      add(host.reserved, it.reserved);
      host.total = sum;
    }
    return kept;
  }

  function renderClusters(clusters) {
    const keep = new Set();
    for (const c of mergeOnScreen(clusters)) {
      const center = [c.lon, c.lat];
      const sig = `${c.lon.toFixed(5)},${c.lat.toFixed(5)}|${JSON.stringify([c.kinds, c.reserved])}`;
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
    }
    for (const [sig, m] of markers) {
      if (!keep.has(sig)) { m.remove(); markers.delete(sig); }
    }
  }

  // Grafico ad anelli concentrici con il totale al centro: esterno = capienza,
  // interno = quota degli oggetti con ciascuna categoria di posti riservati.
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
    const r1 = r * 0.72, r2 = r * 0.55;
    const sum = Object.values(c.reserved).reduce((a, b) => a + b, 0);
    const size = r * 2;
    const el = document.createElement("div");
    el.className = "pie";
    el.innerHTML = `<svg width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">
      <circle cx="${r}" cy="${r}" r="${r}" fill="#fff"/>
      ${ring(r, r, r1 + 1, KINDS.map(([t, color]) => [color, c.kinds[t] || 0]), c.total)}
      <circle cx="${r}" cy="${r}" r="${(r1 + r2) / 2}" fill="none" stroke="#f1f5f9" stroke-width="${r1 - r2}"/>
      ${ring(r, r1, r2, RESERVED.map(([t, color]) => [color, c.reserved[t] || 0]), Math.max(c.total, sum))}
      <text x="50%" y="50%" text-anchor="middle" dominant-baseline="central" font-size="${Math.max(10, Math.round(r2 * 0.62))}">${NUM.format(c.total)}</text></svg>`;
    return el;
  }

  function pieDetails(c) {
    const row = (color, name, n) => `<tr><td><span class="sw" style="background:${color}"></span>${name}</td>
      <td class="n">${PCT.format(n / c.total)}</td><td class="n">${NUM.format(n)}</td></tr>`;
    const rows = (defs, counts) => defs.filter(([t]) => counts[t]).map(([t, color, name]) => row(color, name, counts[t])).join("");
    const reserved = rows(RESERVED, c.reserved);
    return `<div class="pie-details"><b>${NUM.format(c.total)} tra parcheggi e posti singoli</b><table>${rows(KINDS, c.kinds)}
      ${reserved ? `<tr class="sep"><td colspan="3"></td></tr>${reserved}` : ""}</table>
      <div class="hint">Clic per ingrandire</div></div>`;
  }

  // ---------------------------------------------------------------- dettagli
  const CAPACITY_NAME = {
    capacity: "Posti Totali", "capacity:disabled": "Disabili", "capacity:parent": "Famiglie", "capacity:parents": "Famiglie",
    "capacity:baby": "Famiglie", "capacity:charging": "Ricarica", "capacity:woman": "Donne", "capacity:women": "Donne",
    "capacity:man": "Uomini", "capacity:men": "Uomini", "capacity:emergency": "Emergenza",
  };
  const isCapacity = (k) => k === "capacity" || k.startsWith("capacity:");
  const capacityValue = (v) => (/^\d+$/.test(v) ? NUM.format(+v) : { yes: "Sì", no: "No" }[v] || esc(v));
  const badge = (color, name, desc) => `<span class="badge" style="background:${color}" title="${esc(desc)}">${esc(name)}</span>`;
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

  const CHANGESET = { comment: "Capienza dei parcheggi", hashtags: "#parcheggi" };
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

  async function openPopup(id, lngLat) {
    const popup = UI.openDetails(lngLat, () => showShape(null));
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
    const space = p.kind === "space";
    const type = OSM_TYPE[p.id[0]], num = p.id.slice(1);
    const address = [tags["addr:street"], tags["addr:housenumber"]].filter(Boolean).join(", ");
    const capacity = Object.keys(tags).filter(isCapacity).sort((a, b) => a.localeCompare(b));
    const site = website(tags);
    const idUrl = `https://www.openstreetmap.org/edit?editor=id&${type}=${num}#${new URLSearchParams(CHANGESET).toString().replace(/\+/g, "%20")}`;
    popup.setHTML(`<div class="popup">
      <h3>${esc(tags.name || (space ? "Posto riservato" : "Parcheggio"))}</h3>
      ${address ? `<div class="addr">${esc(address)}</div>` : ""}
      <div class="badges">${badge(KIND[p.kind].color, KIND[p.kind].name, KIND[p.kind].desc)}
        ${p.reserved.map((r) => badge(RES[r].color, RES[r].name, RES[r].desc)).join("")}</div>
      ${capacity.length ? `<table class="capacity">${capacity.map((k) =>
        `<tr><th title="${esc(k)}">${esc(CAPACITY_NAME[k] || k.slice(9).replace(/_/g, " "))}</th><td>${capacityValue(tags[k])}</td></tr>`).join("")}</table>`
        : space ? "" : '<div class="muted">Nessuna informazione sulla capienza.</div>'}
      <div class="links"><a href="${esc(p.url)}" target="_blank" rel="noopener">OSM ${type}/${num}</a>
        ${site ? `<a href="${esc(site)}" target="_blank" rel="noopener">Sito web</a>` : ""}</div>
      <div class="editors">
        <a class="ed${p.kind === "none" || p.kind === "partial" ? " primary" : ""}" href="${esc(idUrl)}" target="_blank" rel="noopener">${
          p.kind === "none" || p.kind === "partial" ? "Aggiungi la capienza in iD" : "Modifica in iD"}</a>
        <button type="button" class="ed" data-josm="${esc(JSON.stringify({ lat, lon, select: type + num }))}">Apri in JOSM</button></div>
      ${UI.tagsTable(tags)}
      <div class="muted small-note">Ultima modifica su OSM: ${fmtDate(p.edited_at)} (versione ${NUM.format(p.version)})</div>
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
      for (const key of ALL_KEYS) {
        const n = (key[0] === "k" ? s.kinds : s.reserved)[key.slice(2)] || 0;
        legendItems[key].querySelector(".count").innerHTML = ` · <b>${NUM.format(n)}</b> in Italia`;
      }
      const lots = s.kinds.capacity + s.kinds.partial + s.kinds.none;
      document.getElementById("totals").innerHTML = lots ? `<b>${NUM.format(lots)}</b> parcheggi in Italia,
        <b>${PCT.format(s.kinds.capacity / lots)}</b> con la capienza: <b>${NUM.format(s.capacity_total)}</b> posti in tutto.` : "";
    } catch (err) { /* i totali sono facoltativi */ }
  }

  loadStatus();
  loadStats();
  setInterval(() => { loadStatus(); loadStats(); }, 5 * 60 * 1000);
})();
