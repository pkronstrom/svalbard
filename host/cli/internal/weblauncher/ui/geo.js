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
