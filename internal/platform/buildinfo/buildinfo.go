// Package buildinfo expõe a identidade do build (commit) injetada no link por
// -ldflags. Sem segredo nem dado pessoal: serve só para provar qual build
// responde numa porta (guarda do corte do Caddy em hml, P2 do parecer 5de6241).
package buildinfo

// Commit é o SHA curto do build. O valor padrão "unknown" indica build local
// sem -ldflags "-X .../buildinfo.Commit=<sha>".
var Commit = "unknown"
