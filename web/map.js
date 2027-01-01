/* Ciò che le due schede (app.js e opendata.js) hanno in comune: dati scaricati per
   tile, aggregati ad anelli e simboli. */
window.ParkingMap = (function () {
  "use strict";

  const { num, HOVER } = UI;
  const PCT = new Intl.NumberFormat("it-IT", { style: "percent", maximumFractionDigits: 1 });

  // ---------------------------------------------------------------- dati per tile
  // La vista è divisa in tile (schema web mercator). Ogni tile viene scaricata
  // una sola volta e tenuta in cache: spostando la mappa si scaricano solo le
  // aree mancanti. Se una tile a zoom più basso contiene già tutti i punti
  // (non aggregati), viene riusata per gli zoom più alti senza nuove richieste.
  //  url: indirizzo dell'API; pointsFrom: sotto questo zoom si mostrano sempre aggregati;
  //  shapesFrom: da questo zoom si scaricano anche le aree; draw: ridisegna;
  //  active: la scheda è quella aperta; retry: pulsante "Riprova".
  const MIN_TZ = 3, MAX_TZ = 15;
  const TILE_LIMIT = 4000;   // anche da vicino, oltre questa soglia l'API aggrega
  const GRID = 4;            // celle di aggregazione per lato di tile
  const CACHE_MAX = 600;
  const lon2x = (lon, z) => Math.floor(((lon + 180) / 360) * 2 ** z);
  const lat2y = (lat, z) => {
    const r = (Math.max(-85, Math.min(85, lat)) * Math.PI) / 180;
    return Math.floor(((1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2) * 2 ** z);
  };
  const x2lon = (x, z) => (x / 2 ** z) * 360 - 180;
  const y2lat = (y, z) => (Math.atan(Math.sinh(Math.PI * (1 - (2 * y) / 2 ** z))) * 180) / Math.PI;
  const tileBbox = (z, x, y) => [x2lon(x, z), y2lat(y + 1, z), x2lon(x + 1, z), y2lat(y, z)];

  function tiles(map, { url, pointsFrom, shapesFrom = Infinity, draw, active, retry }) {
    const cache = new Map();   // "z/x/y" -> {clustered, features}
    const pending = new Set();
    let generation = null, loads = 0, failure = null;

    function visible() {
      const z = Math.max(MIN_TZ, Math.min(MAX_TZ, Math.floor(map.getZoom())));
      const b = map.getBounds();
      const x0 = lon2x(Math.max(-180, b.getWest()), z), x1 = lon2x(Math.min(179.999, b.getEast()), z);
      const y0 = lat2y(b.getNorth(), z), y1 = lat2y(b.getSouth(), z);
      const list = [];
      for (let x = x0; x <= x1; x++) for (let y = y0; y <= y1; y++) list.push([z, x, y]);
      return list;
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
    const complete = (z, x, y) => (z >= shapesFrom ? cache.has(`${z}/${x}/${y}`) : !!cached(z, x, y));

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
                                        limit: String(z >= pointsFrom ? TILE_LIMIT : 1), grid: String(GRID),
                                        ...(z >= shapesFrom && { shapes: "yes" }) });
        const fc = await UI.getJSON(`${url}?${q}`);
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

    return {
      // Scarica ciò che manca nella vista.
      async update() {
        const missing = visible().filter(([z, x, y]) => !complete(z, x, y));
        draw();
        if (!missing.length) return;
        const loading = document.getElementById("loading");
        loading.hidden = false;
        if (loads++ === 0) failure = null;
        // Al massimo 6 richieste in parallelo.
        await Promise.all(Array.from({ length: Math.min(6, missing.length) }, async () => {
          while (missing.length) {
            await fetchTile(...missing.shift());
            if (active()) draw();
          }
        }));
        if (--loads > 0) return;
        loading.hidden = true;
        // Senza questo avviso una mappa vuota sembrerebbe un posto senza dati.
        if (active()) UI.dataError(failure, retry);
      },
      // Chiama f una volta per ogni tile in cache che serve alla vista.
      each(f) {
        const used = new Set();
        for (const key of visible()) {
          const t = cached(...key);
          if (t && !used.has(t)) { used.add(t); f(t); }
        }
      },
      // Dati nuovi sul server: la mappa si aggiorna senza ricaricare la pagina.
      refresh(current) {
        if (generation === null || current === undefined || current === generation) return false;
        cache.clear();
        generation = null;
        return true;
      },
    };
  }

  // ---------------------------------------------------------------- aggregati
  // Grafico ad anelli concentrici con il totale al centro. Le misure sono quelle degli altri siti.
  const MIN_SPACING = 110; // distanza minima in px tra i centri di due aggregati
  const sumOf = (counts) => Object.values(counts).reduce((a, b) => a + b, 0);
  const pieRadius = (total) => Math.round(21 + 7 * Math.log10(total + 1));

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

  // Ogni anello è una lista di [colore, quantità]; middleTotal se il medio può superare il totale.
  function pie(total, { outer, middle, inner, middleTotal = total }) {
    const r = pieRadius(total);
    const r1 = r * 0.74, r2 = r * 0.56, r3 = r * 0.47; // limiti degli anelli
    const size = r * 2;
    const el = document.createElement("button");
    el.type = "button";
    el.className = "pie";
    el.innerHTML = `<svg width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">
      <circle cx="${r}" cy="${r}" r="${r}" class="bg"/>
      ${ring(r, r, r1 + 1, outer, total)}
      ${ring(r, r1, r2 + 1, middle, middleTotal)}
      <circle cx="${r}" cy="${r}" r="${(r2 + r3) / 2}" class="track" stroke-width="${r2 - r3}"/>${ring(r, r2, r3, inner, total)}
      <text x="50%" y="50%" text-anchor="middle" dominant-baseline="central" font-size="${Math.max(10, Math.round(r3 * 0.68))}">${num(total)}</text></svg>`;
    return el;
  }

  // Righe del riquadro che si apre al passaggio del mouse.
  const pieRow = (symbol, name, n, total) => `<tr><td>${symbol}${name}</td><td class="n">${PCT.format(n / total)}</td><td class="n">${num(n)}</td></tr>`;
  const pieRing = (name, body) => (body ? `<tr class="ring-name"><td colspan="3">${name}</td></tr>${body}` : "");

  // Gli aggregati sono marker HTML. count(feature) dà { total, ... } con numeri e oggetti di
  // conteggi, o null se i filtri nascondono tutto; element, label e details ne fanno il grafico.
  function clusterLayer(map, { count, element, label, details }) {
    const markers = new Map(); // firma dell'aggregato -> marker
    let hoverPopup = null;
    const PLACE = new Set(["lon", "lat", "x", "y"]);

    // Unisce gli aggregati che sullo schermo si sovrapporrebbero, così la mappa
    // resta leggibile a qualsiasi zoom (anche tra tile diverse).
    function merge(features) {
      const items = [];
      for (const f of features) {
        const c = count(f.properties.counts);
        if (!c?.total) continue;
        const [lon, lat] = f.geometry.coordinates, { x, y } = map.project([lon, lat]);
        items.push({ lon, lat, x, y, ...c });
      }
      items.sort((a, b) => b.total - a.total);
      const kept = [];
      for (const it of items) {
        const host = kept.find((k) => Math.hypot(k.x - it.x, k.y - it.y) < Math.max(MIN_SPACING, pieRadius(k.total) + pieRadius(it.total) + 12));
        if (!host) { kept.push(it); continue; }
        for (const k of PLACE) host[k] = (host[k] * host.total + it[k] * it.total) / (host.total + it.total);
        for (const [k, v] of Object.entries(it)) {
          if (PLACE.has(k)) continue;
          if (typeof v === "number") host[k] += v;
          else for (const [t, n] of Object.entries(v)) host[k][t] = (host[k][t] || 0) + n;
        }
      }
      return kept;
    }

    return function draw(features) {
      const keep = new Set();
      for (const { x, y, lon, lat, ...c } of merge(features)) {
        const center = [lon, lat];
        const sig = `${lon.toFixed(5)},${lat.toFixed(5)}|${JSON.stringify(c)}`;
        keep.add(sig);
        if (markers.has(sig)) continue;
        const el = element(c);
        el.addEventListener("click", (e) => {
          e.stopPropagation();
          hoverPopup?.remove();
          map.easeTo({ center, zoom: Math.min(map.getZoom() + 2, 16) });
        });
        el.addEventListener("pointerenter", (e) => {
          if (e.pointerType !== "mouse" || !HOVER.matches) return; // al tocco: solo ingrandimento
          hoverPopup?.remove();
          hoverPopup = new maplibregl.Popup({ closeButton: false, offset: el.offsetWidth / 2 + 4, className: "pie-popup" })
            .setLngLat(center).setHTML(`<div class="pie-details">${details(c)}<div class="hint">Clic per ingrandire</div></div>`).addTo(map);
        });
        el.addEventListener("pointerleave", () => { hoverPopup?.remove(); hoverPopup = null; });
        markers.set(sig, new maplibregl.Marker({ element: el }).setLngLat(center).addTo(map));
        el.setAttribute("aria-label", label(c)); // dopo addTo, che mette un'etichetta generica
      }
      for (const [sig, m] of markers) {
        if (keep.has(sig)) continue;
        // Chi usa la tastiera resta sulla mappa quando il suo aggregato si divide.
        if (m.getElement() === document.activeElement) map.getCanvas().focus({ preventScroll: true });
        m.remove();
        markers.delete(sig);
      }
      if (!features.length) hoverPopup?.remove();
    };
  }

  // ---------------------------------------------------------------- simboli
  const RATIO = 3, SIZE = 34;
  const glyph = (paths) => `<svg class="icon" viewBox="0 0 24 24" aria-hidden="true">${paths}</svg>`;
  // Un disegno della legenda come forme per il canvas: [forma, spessore].
  function shapesOf(paths) {
    const svg = new DOMParser().parseFromString(`<svg xmlns="http://www.w3.org/2000/svg">${paths}</svg>`, "image/svg+xml").documentElement;
    return [...svg.children].map((el) => {
      const path = new Path2D(el.getAttribute("d") || undefined), n = (a) => +el.getAttribute(a);
      if (el.tagName === "circle") path.arc(n("cx"), n("cy"), n("r"), 0, 2 * Math.PI);
      return [path, n("stroke-width") || 2];
    });
  }
  // Disco (o quadrato) colorato con il disegno bianco; attorno un anello di tratti
  // [colore, inizio, fine] in giri, e in alto a destra un eventuale segno (badge).
  const R = 10.5, RING = 3;
  function drawSymbol({ color, shapes, arcs = [], square = false, badge }) {
    const c = document.createElement("canvas");
    c.width = c.height = SIZE * RATIO;
    const g = c.getContext("2d");
    g.scale(RATIO, RATIO);
    const m = SIZE / 2;
    const disc = (x, y, radius, fill) => { g.beginPath(); g.arc(x, y, radius, 0, 2 * Math.PI); g.fillStyle = fill; g.fill(); };
    const box = (radius, corner, fill) => { g.beginPath(); g.roundRect(m - radius, m - radius, 2 * radius, 2 * radius, corner); g.fillStyle = fill; g.fill(); };
    g.shadowColor = "rgba(16,24,40,.35)"; g.shadowBlur = 2 * RATIO; g.shadowOffsetY = 0.5 * RATIO;
    if (square) box(R + 1.5, 6, "#fff"); else disc(m, m, arcs.length ? R + RING + 1.5 : R + 1.5, "#fff");
    g.shadowColor = "transparent";
    if (square) box(R, 4.5, color); else disc(m, m, R, color);
    g.lineWidth = RING;
    for (const [stroke, from, to] of arcs) {
      g.beginPath(); g.arc(m, m, R + RING / 2, (from - 0.25) * 2 * Math.PI, (to - 0.25) * 2 * Math.PI); g.strokeStyle = stroke; g.stroke();
    }
    const k = 14 / 24;
    g.save();
    g.translate(m - 12 * k, m - 12 * k); g.scale(k, k);
    g.strokeStyle = "#fff"; g.lineCap = g.lineJoin = "round";
    for (const [path, width] of shapes) { g.lineWidth = width; g.stroke(path); }
    g.restore();
    if (badge) {
      const d = square ? R - 1 : (arcs.length ? R + RING : R) * Math.SQRT1_2;
      badge(g, disc, m + d, m - d);
    }
    return g.getImageData(0, 0, c.width, c.height);
  }

  return { tiles, clusterLayer, pie, pieRow, pieRing, sumOf, glyph, shapesOf, drawSymbol, RATIO, PCT };
})();
