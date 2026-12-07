package aion2

import (
	"bufio"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// captureLine reconoce una línea del log de sesión:
//
//	+12.345 S2C stream=1 len=42 aabbcc...
var captureLine = regexp.MustCompile(`^\+([0-9.]+) (S2C|C2S) stream=(\d+) len=(\d+) ([0-9a-f]+)$`)

// feedCapture pasa un log de sesión por el parser exactamente como lo hace el
// pipeline en vivo (un buffer por stream TCP, en orden de captura). Si onSnapshot
// está definido, se llama tras cada segmento alimentado con la tabla actual.
func feedCapture(t *testing.T, path string, onSnapshot func(sec float64, snap Snapshot)) (*Combat, Snapshot) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open capture: %v", err)
	}
	defer f.Close()

	combat := NewCombat()
	parser := NewParser(combat)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var maxSec float64

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		m := captureLine.FindStringSubmatch(sc.Text())
		if m == nil || m[2] != "S2C" {
			continue
		}
		sec, _ := strconv.ParseFloat(m[1], 64)
		if sec > maxSec {
			maxSec = sec
		}
		stream, _ := strconv.ParseInt(m[3], 10, 64)
		data, err := hex.DecodeString(m[5])
		if err != nil {
			continue
		}
		ts := base.Add(time.Duration(sec * float64(time.Second)))
		parser.Feed(stream, data, ts)
		if onSnapshot != nil {
			onSnapshot(sec, combat.Snapshot(ts))
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan capture: %v", err)
	}
	return combat, combat.Snapshot(base.Add(time.Duration(maxSec * float64(time.Second))))
}

// replayCapture alimenta un log de sesión y devuelve la tabla final.
func replayCapture(t *testing.T, path string) (*Combat, Snapshot) {
	t.Helper()
	return feedCapture(t, path, nil)
}

func capturePath(name string) string {
	return filepath.Join("..", "captures", name)
}

func findEntity(t *testing.T, c *Combat, id int) Entity {
	t.Helper()
	for _, e := range c.Entities() {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("entity #%d not found", id)
	return Entity{}
}

// TestCaptureTemplar fija una pelea en solitario: un único encuentro con el daño
// solo del personaje local. El nombre del personaje se lee de la captura en vez
// de estar fijado, para no dejar ningún nombre real de jugador en el código.
func TestCaptureTemplar(t *testing.T) {
	path := capturePath("session-20261016-215243.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("capture not present: %v", err)
	}

	combat, snap := replayCapture(t, path)

	if snap.SelfID != 15664 || snap.Self == "" {
		t.Errorf("self = #%d %q, want #15664 with a name", snap.SelfID, snap.Self)
	}
	self := findEntity(t, combat, 15664)
	if cls, _ := ClassName(self.Class); self.Class != 11 || cls != "Templar" {
		t.Errorf("self class = %d (%s), want 11 Templar", self.Class, cls)
	}
	if self.Level != 45 {
		t.Errorf("self level = %d, want 45", self.Level)
	}
	if len(snap.Party) != 0 {
		t.Errorf("party = %v, want empty", snap.Party)
	}
	if len(snap.Members) != 1 {
		t.Fatalf("members = %+v, want exactly the player", snap.Members)
	}
	m := snap.Members[0]
	if m.Name != snap.Self || !m.Self {
		t.Errorf("member = %+v, want the local player", m)
	}
	if m.Class != "Templar" {
		t.Errorf("member class = %q, want Templar", m.Class)
	}
	// 666964/89 de golpes directos (04 38) más 40856 en 20 ticks de DoT (05 38):
	// 10 de Punishment y 10 del Theostone de Santras.
	if m.Damage != 707820 || m.Hits != 109 || m.Crits != 25 {
		t.Errorf("damage/hits/crits = %d/%d/%d, want 707820/109/25", m.Damage, m.Hits, m.Crits)
	}
	// Poach drena vida: su curación llega como 05 38 (EffectDirect sin ticks)
	// sobre uno mismo, 2506. Warding Strike (2002+2094) y Noble Armor (3253)
	// llegan como 04 38 con cifra sobre uno mismo y también cuentan.
	if len(snap.Healing) != 1 || snap.Healing[0].Value != 9855 || snap.Healing[0].Hits != 4 {
		t.Errorf("healing = %+v, want 9855 in 4 hits (Poach + Warding Strike + Noble Armor)", snap.Healing)
	}
}

// TestCaptureSorcererNoBystanders fija la regresión clave: en una zona poblada la
// tabla muestra solo al jugador local, nunca el daño de otros jugadores.
func TestCaptureSorcererNoBystanders(t *testing.T) {
	path := capturePath("session-20261016-221433.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("capture not present: %v", err)
	}

	combat, snap := replayCapture(t, path)

	if snap.Self == "" {
		t.Fatalf("self has no name: %+v", snap)
	}
	self := findEntity(t, combat, snap.SelfID)
	if cls, _ := ClassName(self.Class); self.Class < 25 || self.Class > 28 || cls != "Sorcerer" {
		t.Errorf("self class = %d (%s), want a Sorcerer (25-28)", self.Class, cls)
	}
	if len(snap.Party) != 0 {
		t.Errorf("party = %v, want empty", snap.Party)
	}
	if len(snap.Members) != 1 {
		t.Fatalf("members = %+v, want only the local player", snap.Members)
	}
	if snap.Members[0].Name != snap.Self {
		t.Errorf("member = %q, want the local player %q", snap.Members[0].Name, snap.Self)
	}

	// Otros jugadores vistos vía 45 36 no deben aparecer en la tabla.
	board := map[int]bool{}
	for _, m := range snap.Members {
		board[m.ID] = true
	}
	for _, e := range combat.Entities() {
		if e.Name == "" || e.Self || e.NPC {
			continue
		}
		if board[e.ID] {
			t.Errorf("bystander %q (#%d) leaked into the DPS board", e.Name, e.ID)
		}
	}
}

// TestCaptureGroupNoDuplicateNames reproduce una incursión a mazmorra y comprueba
// que la tabla nunca lista dos veces al mismo jugador, aunque las mascotas y los
// hechizos de suelo peleen bajo el nombre de su dueño y el juego reasigne ids de
// entidad al cargar zona. Los nombres del roster se derivan de la captura, no
// están fijados.
func TestCaptureGroupNoDuplicateNames(t *testing.T) {
	path := capturePath("session-20261017-015343.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("capture not present: %v", err)
	}

	const wantPartySize = 5
	maxNamed := 0

	combat, snap := feedCapture(t, path, func(sec float64, s Snapshot) {
		seen := map[string]int{}
		for _, m := range s.Members {
			if m.Name == "" || strings.HasPrefix(m.Name, "#") {
				continue
			}
			seen[m.Name]++
		}
		for name, n := range seen {
			if n > 1 {
				t.Errorf("duplicate name %q (%d rows) at t=%.1fs", name, n, sec)
			}
		}
		if len(seen) > maxNamed {
			maxNamed = len(seen)
		}
	})

	if len(snap.Party) != wantPartySize {
		t.Errorf("party size = %d (%v), want %d", len(snap.Party), snap.Party, wantPartySize)
	}
	if snap.Self == "" {
		t.Fatal("self has no name")
	}
	if !contains(snap.Party, snap.Self) {
		t.Errorf("self %q not in party %v", snap.Self, snap.Party)
	}
	// Cada nombre del roster debe pertenecer a una entidad jugador real vista.
	players := map[string]bool{}
	for _, e := range combat.Entities() {
		if e.Name != "" && (e.IsPlayer || e.Self) {
			players[e.Name] = true
		}
	}
	for _, name := range snap.Party {
		if !players[name] {
			t.Errorf("roster name %q has no player entity", name)
		}
	}
	if maxNamed > wantPartySize {
		t.Errorf("board showed %d named rows, more than the %d party members", maxNamed, wantPartySize)
	}
	for _, m := range snap.Members {
		if m.Name == "" {
			t.Errorf("board row without a name: %+v", m)
		}
	}
}

// TestCaptureDraupnirBossPhaseNoReset reproduce el bug del último jefe de
// Draupnir: los huecos de fase no deben partir el encuentro. La captura tenía
// cuatro fragmentos que antes se mostraban por separado; ahora deben aparecer
// como un único encuentro de ~113 s.
func TestCaptureDraupnirBossPhaseNoReset(t *testing.T) {
	path := capturePath("session-20261031-012449.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("capture not present: %v", err)
	}

	combat, snap := replayCapture(t, path)
	if !snap.IsBoss || snap.BossID != 62324 || snap.Boss != "Transcendent Bakarma" {
		t.Fatalf("boss = %q id=%d isBoss=%v, want Transcendent Bakarma #62324", snap.Boss, snap.BossID, snap.IsBoss)
	}
	if snap.Elapsed < 112 || snap.Elapsed > 114 {
		t.Errorf("elapsed = %.1f, want ~113s", snap.Elapsed)
	}
	var total int64
	for _, m := range snap.Members {
		total += m.Damage
	}
	// Antes se aceptaba >7.8M, pero ese total incluía como daño los 04 38 de
	// curación de los sanadores sobre el grupo. Sin ellos y con los DoT de 05 38
	// queda en ~7.74M.
	if total < 7_700_000 {
		t.Errorf("total damage = %d, want the merged boss fight (>7.7M)", total)
	}
	// Ninguna habilidad de curación debe aparecer en el desglose de daño.
	for _, m := range snap.Members {
		d := combat.MemberDetailFor(time.Time{}, snap.ID, m.Key, MetricDamage)
		for _, s := range d.Skills {
			switch s.Name {
			case "Recuperation", "Radiant Benediction", "Radiant Recovery", "Healing Light":
				t.Errorf("%s damage breakdown contains heal skill %q (%d)", m.Name, s.Name, s.Damage)
			}
		}
	}
	// Con un Clérigo y dos Chanters en el grupo, la pestaña de curación no puede
	// estar vacía y el Clérigo debe encabezarla.
	if len(snap.Healing) < 3 {
		t.Fatalf("healing = %+v, want at least the three healers", snap.Healing)
	}
	if snap.Healing[0].Class != "Cleric" || snap.Healing[0].Value < 200_000 {
		t.Errorf("top healer = %+v, want the Cleric with >200k", snap.Healing[0])
	}
	// Las curaciones directas del Clérigo (04 38 con cifra sobre el grupo) deben
	// estar en su pestaña de curación, y sus DoT (05 38) en la de daño.
	cleric := snap.Healing[0].Key
	heals := map[string]int64{}
	for _, s := range combat.MemberDetailFor(time.Time{}, snap.ID, cleric, MetricHealing).Skills {
		heals[s.Name] += s.Damage
	}
	for _, name := range []string{"Healing Light", "Radiant Benediction", "Radiant Recovery", "Light of Regeneration"} {
		if heals[name] <= 0 {
			t.Errorf("Cleric healing breakdown lacks %q: %v", name, heals)
		}
	}
	// Light of Regeneration es un HoT: su reserva (EffectDirect) no se suma a
	// los ticks. Con la reserva duplicada pasaba de 100k.
	if v := heals["Light of Regeneration"]; v > 60_000 {
		t.Errorf("Light of Regeneration = %d, want <60k (HoT pool counted twice?)", v)
	}
	dots := map[string]int64{}
	for _, s := range combat.MemberDetailFor(time.Time{}, snap.ID, cleric, MetricDamage).Skills {
		dots[s.Name] += s.Damage
	}
	for _, name := range []string{"Chain of Torment", "Earth Punishment", "Debilitating Mark"} {
		if dots[name] < 30_000 {
			t.Errorf("Cleric damage %q = %d, want its DoT ticks included (>30k)", name, dots[name])
		}
	}
	if len(snap.Taken) == 0 {
		t.Error("taken is empty, want damage received during the boss fight")
	}
	e := findEntity(t, combat, 62324)
	if !e.Boss || !e.Removed {
		t.Errorf("entity = %+v, want boss marked and removed", e)
	}
}

// TestCaptureFireTempleSorcererSummons reproduce Fire Temple (difícil) con tres
// jefes. Los hechizos de suelo del Hechicero (Bittercold Wind, Fire Wall) llegan
// como entidades sin nombre ni dueño y antes se perdían (~1M en el último jefe).
// Las cifras de referencia vienen de otro medidor sobre el mismo combate.
func TestCaptureFireTempleSorcererSummons(t *testing.T) {
	path := capturePath("session-20261207-180811.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("capture not present: %v", err)
	}

	combat, snap := replayCapture(t, path)
	if !snap.IsBoss || snap.BossID != 17025 || snap.Boss != "Kromede's Desire" {
		t.Fatalf("last encounter boss = %q id=%d, want Kromede's Desire #17025", snap.Boss, snap.BossID)
	}
	if snap.Elapsed < 109 || snap.Elapsed > 110.5 {
		t.Errorf("elapsed = %.1f, want ~109.6s", snap.Elapsed)
	}
	// El historial va del más reciente al más antiguo; el nombre sale del
	// catálogo de NPC por el id de plantilla del spawn.
	hist := combat.History(time.Time{})
	if len(hist) != 2 || hist[0].Boss != "Black Smoke Murute" || hist[1].Boss != "Red Spark Ignus" {
		t.Errorf("history = %+v, want Black Smoke Murute and Red Spark Ignus", hist)
	}

	want := map[string]int64{
		"Cleric":   7_540_000,
		"Sorcerer": 6_850_000,
		"Chanter":  6_230_000,
		"Templar":  5_510_000,
		"Ranger":   3_740_000,
	}
	byClass := map[string]MemberStat{}
	for _, m := range snap.Members {
		byClass[m.Class] = m
	}
	for class, ref := range want {
		m, ok := byClass[class]
		if !ok {
			t.Errorf("no %s row in %+v", class, snap.Members)
			continue
		}
		if d := float64(m.Damage-ref) / float64(ref); d < -0.01 || d > 0.01 {
			t.Errorf("%s damage = %d, want %d ±1%%", class, m.Damage, ref)
		}
	}

	sorc := byClass["Sorcerer"]
	skills := map[string]int64{}
	for _, s := range combat.MemberDetailFor(time.Time{}, snap.ID, sorc.Key, MetricDamage).Skills {
		skills[s.Name] += s.Damage
	}
	for _, name := range []string{"Bittercold Wind", "Fire Wall"} {
		if skills[name] <= 0 {
			t.Errorf("Sorcerer breakdown lacks %q: %v", name, skills)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
