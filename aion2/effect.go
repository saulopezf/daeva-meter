package aion2

import "encoding/binary"

// parseEffect parsea un paquete de efecto 05 38: el resultado de una curación,
// un HoT, un DoT o un escudo. Las curaciones nunca llevan cifra en 04 38 (allí
// solo se anuncia el lanzamiento, con layout 0); la cantidad llega aquí.
//
// Estructura observada en capturas reales:
//
//	target(varint) kind(varint) actor(varint) val(varint) castId(u32)
//	amount(varint) [tick(varint) solo si kind == 11] skill(u32 LE)
//
// kind 9 es un efecto instantáneo, 10 un tick periódico y 11 un tick con
// reserva: amount es lo que queda por aplicar y tick lo aplicado en este paquete.
// El resto de kinds (48 es con diferencia el más frecuente) son cambios de
// estado sin cifra de vida y se ignoran. castId coincide con el del registro
// 04 38 del lanzamiento; val no tiene un significado claro y no se usa.
//
// El paquete no dice si la cifra cura o daña: lo decide Combat.AddEffect.
func (p *Parser) parseEffect(pkt []byte) bool {
	ef, ok := p.decodeEffect(pkt)
	if !ok {
		return false
	}
	p.combat.AddEffect(p.now, ef)
	return true
}

// decodeEffect valida y decodifica un frame 05 38 completo (con el varint de
// longitud inicial).
func (p *Parser) decodeEffect(pkt []byte) (Effect, bool) {
	_, n := readVarint(pkt, 0)
	if n <= 0 || n+1 >= len(pkt) || pkt[n] != 0x05 || pkt[n+1] != 0x38 {
		return Effect{}, false
	}
	off := n + 2
	target, ok := tryVarint(pkt, &off)
	if !ok || !p.plausibleID(target) {
		return Effect{}, false
	}
	kind, ok := tryVarint(pkt, &off)
	if !ok || (kind != EffectDirect && kind != EffectPeriodic && kind != EffectTick) {
		return Effect{}, false
	}
	actor, ok := tryVarint(pkt, &off)
	if !ok || !p.plausibleID(actor) {
		return Effect{}, false
	}
	if _, ok = tryVarint(pkt, &off); !ok { // val (sin uso)
		return Effect{}, false
	}
	if off+4 > len(pkt) {
		return Effect{}, false
	}
	off += 4 // castId
	amount, ok := tryVarint(pkt, &off)
	if !ok {
		return Effect{}, false
	}
	if kind == EffectTick {
		if amount, ok = tryVarint(pkt, &off); !ok {
			return Effect{}, false
		}
	}
	if off+4 > len(pkt) {
		return Effect{}, false
	}
	skill := int64(binary.LittleEndian.Uint32(pkt[off:]))
	off += 4
	// El frame debe terminar justo tras la habilidad: si sobran bytes, la
	// estructura no es la esperada y la cifra no es fiable.
	if off != len(pkt) {
		return Effect{}, false
	}
	if skill >= 3_000_000 && skill <= 3_099_999 {
		skill = skill*10 + 1 // normaliza ids de habilidad "cortos" (igual que 04 38)
	}
	if skill < 1_000_000 || skill > 299_999_999 {
		return Effect{}, false
	}
	if amount <= 0 || amount > 10_000_000 {
		return Effect{}, false
	}
	return Effect{Target: target, Actor: actor, Skill: int(skill), Amount: amount, Kind: kind}, true
}
