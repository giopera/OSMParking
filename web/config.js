// Dove si trova l'API. Per le prove in locale: ?api=http://localhost:8082
window.PARKING_CONFIG = {
  apiUrl: "https://api-parking.giope.re",
  // Mappa di base: MapTiler (schema OpenMapTiles), stile "openstreetmap", con la
  // stessa chiave di CSCS e FSCS. La chiave è pubblica per natura (viene inviata
  // dal browser): su cloud.maptiler.com va limitata ai domini dei siti.
  maptilerKey: "WaijOQrVc5WJRYoGXHQb",
  maptilerMap: "openstreetmap",
  maptilerMapDark: "openstreetmap-dark", // tema scuro
  // Se MapTiler rifiuta la richiesta: tile vettoriali ufficiali di OpenStreetMap
  // (Shortbread, stile CC0 "colorful"; stile, sprite e font copiati in basemap/).
  fallbackStyleUrl: "basemap/colorful.json",
  center: [12.5, 42.2],
  zoom: 5.4,
};
