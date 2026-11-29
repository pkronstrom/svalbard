// ETRS-TM35FIN, the grid of Finnish maps: transverse Mercator on GRS80,
// central meridian 27° E, scale 0.9996, false easting 500 000 m. The Krüger
// series of JHS 154 keep both directions within a millimetre in Finland.

const a = 6378137, f = 1 / 298.257222101, k0 = 0.9996, lon0 = 27 * Math.PI / 180, e0 = 500000;
const n = f / (2 - f), e = Math.sqrt(f * (2 - f));
const A1 = a / (1 + n) * (1 + n ** 2 / 4 + n ** 4 / 64);
const forward = [n / 2 - 2 * n ** 2 / 3 + 5 * n ** 3 / 16 + 41 * n ** 4 / 180,
  13 * n ** 2 / 48 - 3 * n ** 3 / 5 + 557 * n ** 4 / 1440,
  61 * n ** 3 / 240 - 103 * n ** 4 / 140,
  49561 * n ** 4 / 161280];
const inverse = [n / 2 - 2 * n ** 2 / 3 + 37 * n ** 3 / 96 - n ** 4 / 360,
  n ** 2 / 48 + n ** 3 / 15 - 437 * n ** 4 / 1440,
  17 * n ** 3 / 480 - 37 * n ** 4 / 840,
  4397 * n ** 4 / 161280];

// tm35 returns [easting, northing] in metres for a WGS84 longitude and latitude.
export function tm35(lon, lat) {
  const phi = lat * Math.PI / 180, l = lon * Math.PI / 180 - lon0;
  const q = Math.asinh(Math.tan(phi)) - e * Math.atanh(e * Math.sin(phi));
  const beta = Math.atan(Math.sinh(q));
  const eta1 = Math.atanh(Math.cos(beta) * Math.sin(l)), zeta1 = Math.asin(Math.sin(beta) * Math.cosh(eta1));
  let zeta = zeta1, eta = eta1;
  forward.forEach((h, i) => {
    const k = 2 * (i + 1);
    zeta += h * Math.sin(k * zeta1) * Math.cosh(k * eta1);
    eta += h * Math.cos(k * zeta1) * Math.sinh(k * eta1);
  });
  return [A1 * eta * k0 + e0, A1 * zeta * k0];
}

// lonLat returns [longitude, latitude] for an ETRS-TM35FIN easting and northing.
export function lonLat(easting, northing) {
  const zeta = northing / (A1 * k0), eta = (easting - e0) / (A1 * k0);
  let zeta1 = zeta, eta1 = eta;
  inverse.forEach((h, i) => {
    const k = 2 * (i + 1);
    zeta1 -= h * Math.sin(k * zeta) * Math.cosh(k * eta);
    eta1 -= h * Math.cos(k * zeta) * Math.sinh(k * eta);
  });
  const beta = Math.asin(Math.sin(zeta1) / Math.cosh(eta1));
  const l = Math.asin(Math.tanh(eta1) / Math.cos(beta));
  const q = Math.asinh(Math.tan(beta));
  let q1 = q;
  for (let i = 0; i < 6; i++) q1 = q + e * Math.atanh(e * Math.tanh(q1));
  return [(l + lon0) * 180 / Math.PI, Math.atan(Math.sinh(q1)) * 180 / Math.PI];
}

export function formatLatLon(lon, lat) {
  return Math.abs(lat).toFixed(5) + "° " + (lat < 0 ? "S" : "N") + "  " + Math.abs(lon).toFixed(5) + "° " + (lon < 0 ? "W" : "E");
}

export function formatTM35(lon, lat) {
  const [east, north] = tm35(lon, lat);
  return "N " + Math.round(north) + "  E " + Math.round(east);
}

// parseCoordinate reads a typed position as [longitude, latitude], or null:
// decimal degrees ("60.17, 24.94", "60.17N 24.94E"), degrees and minutes or
// seconds ("60°10′12″N 24°56′18″E", "60 10.2 N 24 56.3 E"), or ETRS-TM35FIN
// metres ("N 6672118 E 385611", "6672118 385611"). Latitude comes first
// unless the letters say otherwise.
export function parseCoordinate(text) {
  const clean = text.trim().replace(/,(?=\d)/g, ".").replace(/[;,]/g, " ").replace(/\s+/g, " ");
  const metres = clean.match(/^(?:([NE])\s*)?(\d{6,7}(?:\.\d+)?)\s+(?:([NE])\s*)?(\d{6,7}(?:\.\d+)?)$/i);
  if (metres) {
    let [a, b] = [Number(metres[2]), Number(metres[4])];
    const first = (metres[1] || metres[3] || "").toUpperCase();
    if (first === "E" || (!first && a < b)) [a, b] = [b, a];
    if (a < 6.5e6 || a > 7.9e6 || b < 0 || b > 1e6) return null;
    const [lon, lat] = lonLat(b, a);
    return [lon, lat];
  }
  // Two plain numbers are decimal degrees, latitude first.
  const pair = clean.match(/^(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)$/);
  if (pair) {
    const lat = Number(pair[1]), lon = Number(pair[2]);
    return Math.abs(lat) <= 90 && Math.abs(lon) <= 180 ? [lon, lat] : null;
  }
  const parts = [...clean.matchAll(/(-?\d+(?:\.\d+)?)\s*[°º]?\s*(?:(\d+(?:\.\d+)?)\s*['′]?\s*(?:(\d+(?:\.\d+)?)\s*["″]?)?)?\s*([NSEWnsew])?/g)]
    .filter(m => m[0].trim());
  if (parts.length !== 2) return null;
  const value = m => {
    const degrees = Number(m[1]), minutes = Number(m[2] || 0), seconds = Number(m[3] || 0);
    if (minutes >= 60 || seconds >= 60) return NaN;
    const sign = degrees < 0 || /[SWsw]/.test(m[4] || "") ? -1 : 1;
    return sign * (Math.abs(degrees) + minutes / 60 + seconds / 3600);
  };
  let [first, second] = parts;
  if (/[EWew]/.test(first[4] || "") || /[NSns]/.test(second[4] || "")) [first, second] = [second, first];
  const lat = value(first), lon = value(second);
  if (!Number.isFinite(lat) || !Number.isFinite(lon) || Math.abs(lat) > 90 || Math.abs(lon) > 180) return null;
  return [lon, lat];
}
