# Security TODO

Known vulnerabilities in this project's dependencies, at or above the
watch threshold. Items are written by `cve-watch` (dev_team) and triaged by
`security-advisor`; the `<!-- cve-watch:... -->` marker on each item is how
later sweeps recognize it, so keep it. A sweep ticks an item once the
vulnerability is no longer detected. Delete ticked items whenever you like.

- [x] **high 8.7** GHSA-fc5q-39xc-vjpf (CVE-2026-112366) · npm `picomatch` 4.0.7 → fixed after 4.0.7 · `web/package-lock.json` · found 2026-11-18 · gone 2026-11-19 <!-- cve-watch:GHSA-fc5q-39xc-vjpf:npm/picomatch -->
  picomatch vulnerable to ReDoS through single-branch repeated extglobs https://osv.dev/vulnerability/GHSA-fc5q-39xc-vjpf

- [ ] **unknown** GO-2026-7051 (CVE-2026-97044) · Go `golang.org/x/net` 0.50.0 → fix 0.64.0 · `tools/webrtccheck/go.mod` · found 2026-12-11 · not reachable per call analysis <!-- cve-watch:GO-2026-7051:Go/golang.org/x/net -->
  Excessive CPU consumption in IDNA processing in net/http https://osv.dev/vulnerability/GO-2026-7051
- [ ] **unknown** GO-2026-7052 (CVE-2026-97047) · Go `golang.org/x/net` 0.50.0 → fix 0.64.0 · `tools/webrtccheck/go.mod` · found 2026-12-11 · not reachable per call analysis <!-- cve-watch:GO-2026-7052:Go/golang.org/x/net -->
  Excessive CPU usage in ReverseProxy when forwarding many trailers in net/http/httputil https://osv.dev/vulnerability/GO-2026-7052
