package aion2

import (
	"encoding/hex"
	"testing"
	"time"
)

// TestDecodeEffectVectors comprueba decodeEffect contra frames 05 38 reales
// (con su varint de longitud) sacados de captures/session-20261024-015905.txt.
func TestDecodeEffectVectors(t *testing.T) {
	cases := []struct {
		name string
		hex  string
		ok   bool
		want Effect
	}{
		{
			name: "direct effect (Light of Regeneration HoT applied)",
			hex:  "170538FF6309A824FC03FB7BDD65FE1E5CC60401",
			ok:   true,
			want: Effect{Target: 12799, Actor: 4648, Skill: 17090140, Amount: 3966, Kind: EffectDirect},
		},
		{
			name: "HoT tick with reserve uses the tick",
			hex:  "190538AA200BAA20F0022B74DD65A115D30248C60401",
			ok:   true,
			want: Effect{Target: 4138, Actor: 4138, Skill: 17090120, Amount: 339, Kind: EffectTick},
		},
		{
			name: "periodic DoT tick",
			hex:  "170538C6C6020AF84D018BAF3360A408D047F600",
			ok:   true,
			want: Effect{Target: 41798, Actor: 9976, Skill: 16140240, Amount: 1060, Kind: EffectPeriodic},
		},
		{
			name: "status effect (kind 48) is ignored",
			hex:  "190538AABE0130AABE01D32ADB408B099D5CC659D100",
			ok:   false,
		},
		{
			name: "trailing bytes are rejected",
			hex:  "180538FF6309A824FC03FB7BDD65FE1E5CC6040100",
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := hex.DecodeString(tc.hex)
			if err != nil {
				t.Fatalf("bad hex: %v", err)
			}
			p := NewParser(NewCombat())
			got, ok := p.decodeEffect(raw)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (effect %+v)", ok, tc.ok, got)
			}
			if ok && got != tc.want {
				t.Errorf("effect = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// newHealParty monta un grupo con el jugador local (Hero, Clérigo), un tanque
// y un mob, y abre un encuentro con un golpe del jugador.
func newHealParty(t0 time.Time) *Combat {
	c := NewCombat()
	c.SetIdentity(100, "Hero", true, 0, 29, 40)
	c.SetParty([]rosterMember{{Name: "Tank", Class: 11, Level: 40}})
	c.SetIdentity(200, "Tank", false, 0, 11, 40)
	c.MarkNPC(900, 0)
	c.AddHit(t0, Hit{Actor: 100, Target: 900, Skill: 111, Damage: 100, HitType: 1})
	return c
}

// TestAddEffectClassification comprueba la clasificación relacional de 05 38.
func TestAddEffectClassification(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := newHealParty(t0)
	c.SetIdentity(300, "Stranger", false, 0, 29, 40) // jugador fuera del grupo
	classes := map[string]int{}
	c.OnEffect = func(_ Effect, class string) { classes[class]++ }

	ts := t0.Add(time.Second)
	c.AddEffect(ts, Effect{Actor: 100, Target: 200, Skill: 17090140, Amount: 400, Kind: EffectDirect})   // curación al tanque
	c.AddEffect(ts, Effect{Actor: 100, Target: 100, Skill: 17090120, Amount: 50, Kind: EffectTick})      // HoT propio
	c.AddEffect(ts, Effect{Actor: 100, Target: 900, Skill: 17070340, Amount: 70, Kind: EffectPeriodic})  // DoT al mob
	c.AddEffect(ts, Effect{Actor: 900, Target: 200, Skill: 1_234_567, Amount: 30, Kind: EffectPeriodic}) // DoT del mob
	c.AddEffect(ts, Effect{Actor: 300, Target: 200, Skill: 17090140, Amount: 999, Kind: EffectDirect})   // curación ajena
	c.AddEffect(ts, Effect{Actor: 100, Target: 300, Skill: 17090140, Amount: 999, Kind: EffectDirect})   // curación a un ajeno

	if classes["heal"] != 2 || classes["damage"] != 1 || classes["taken"] != 1 || classes["drop"] != 2 {
		t.Errorf("classes = %v, want heal=2 damage=1 taken=1 drop=2", classes)
	}
	snap := c.Snapshot(ts)
	if len(snap.Members) != 1 || snap.Members[0].Damage != 170 || snap.Members[0].Hits != 2 {
		t.Errorf("members = %+v, want Hero with 170 in 2 hits", snap.Members)
	}
	if len(snap.Healing) != 1 || snap.Healing[0].Name != "Hero" || snap.Healing[0].Value != 450 {
		t.Errorf("healing = %+v, want Hero with 450", snap.Healing)
	}
	if len(snap.Taken) != 1 || snap.Taken[0].Name != "Tank" || snap.Taken[0].Value != 30 {
		t.Errorf("taken = %+v, want Tank with 30", snap.Taken)
	}
}

// TestHealEffectThroughParser recorre el camino completo: un frame 05 38 entra
// por el parser y acaba en la pestaña de curación.
func TestHealEffectThroughParser(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := NewCombat()
	c.SetIdentity(4648, "Healer", true, 0, 29, 40)
	c.SetParty([]rosterMember{{Name: "Tank", Class: 11, Level: 40}})
	c.SetIdentity(12799, "Tank", false, 0, 11, 40)
	c.MarkNPC(900, 0)
	c.AddHit(t0, Hit{Actor: 4648, Target: 900, Skill: 111, Damage: 100, HitType: 1})

	raw, _ := hex.DecodeString("170538FF6309A824FC03FB7BDD65FE1E5CC60401")
	p := NewParser(c)
	p.ConsumeStream(raw, t0.Add(time.Second))

	snap := c.Snapshot(t0.Add(time.Second))
	if len(snap.Healing) != 1 || snap.Healing[0].Value != 3966 {
		t.Fatalf("healing = %+v, want Healer with 3966", snap.Healing)
	}
	d := c.MemberDetailFor(t0.Add(time.Second), 0, snap.Healing[0].Key, MetricHealing)
	if len(d.Skills) != 1 || d.Skills[0].ID != 17090140 {
		t.Errorf("healing skills = %+v, want Light of Regeneration", d.Skills)
	}
}

// TestHealEffectsDoNotOpenEncounters: un HoT que sigue corriendo tras la pelea
// no crea un combate nuevo.
func TestHealEffectsDoNotOpenEncounters(t *testing.T) {
	c := NewCombat()
	c.SetIdentity(100, "Hero", true, 0, 29, 40)
	c.AddEffect(time.Unix(1000, 0), Effect{Actor: 100, Target: 100, Skill: 17090120, Amount: 50, Kind: EffectTick})
	if snap := c.Snapshot(time.Unix(1000, 0)); snap.ID != 0 {
		t.Errorf("snapshot = %+v, want no encounter", snap)
	}
}

// TestFriendlyHitIsHealing: un 04 38 con cifra de un miembro sobre otro (o
// sobre sí mismo) es una curación directa: no suma daño y sí curación.
func TestFriendlyHitIsHealing(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := newHealParty(t0)
	ts := t0.Add(time.Second)
	c.AddHit(ts, Hit{Actor: 100, Target: 200, Skill: 17800001, Damage: 671, HitType: 2}) // Radiant Benediction al tanque
	c.AddHit(ts, Hit{Actor: 100, Target: 100, Skill: 17800001, Damage: 733, HitType: 2}) // y a sí mismo
	c.AddHit(ts, Hit{Actor: 100, Target: 100, Skill: 13260230, Damage: 100_000, HitType: 2})
	snap := c.Snapshot(ts)
	if len(snap.Members) != 1 || snap.Members[0].Damage != 100 {
		t.Errorf("members = %+v, want only the 100 dealt to the mob", snap.Members)
	}
	if len(snap.Healing) != 1 || snap.Healing[0].Value != 671+733 || snap.Healing[0].Hits != 2 {
		t.Errorf("healing = %+v, want Hero with 1404 in 2 hits (sentinel 100000 ignored)", snap.Healing)
	}
}

// TestFriendlyHitFromParser recorre un 04 38 real de Radiant Benediction
// (Clérigo #8087 sobre #1434, 671 curados) por el parser.
func TestFriendlyHitFromParser(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := NewCombat()
	c.SetIdentity(8087, "Healer", true, 0, 29, 40)
	c.SetParty([]rosterMember{{Name: "Tank", Class: 33, Level: 40}})
	c.SetIdentity(1434, "Tank", false, 0, 33, 40)
	c.MarkNPC(900, 0)
	c.AddHit(t0, Hit{Actor: 8087, Target: 900, Skill: 17050000, Damage: 100, HitType: 2})

	raw, _ := hex.DecodeString("2004389a0b0400973f419b0f0137026fa5186a01000000ca5c9f050100")
	NewParser(c).ConsumeStream(raw, t0.Add(time.Second))

	snap := c.Snapshot(t0.Add(time.Second))
	if len(snap.Members) != 1 || snap.Members[0].Damage != 100 {
		t.Errorf("members = %+v, want only the 100 dealt to the mob", snap.Members)
	}
	if len(snap.Healing) != 1 || snap.Healing[0].Value != 671 {
		t.Fatalf("healing = %+v, want Healer with 671", snap.Healing)
	}
}

// TestHoTPoolIsNotCounted: un EffectDirect seguido de ticks del mismo HoT era
// su reserva: solo cuentan los ticks. Sin ticks (Poach) cuenta la cifra.
func TestHoTPoolIsNotCounted(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := newHealParty(t0)
	ts := t0.Add(time.Second)
	hot := Effect{Actor: 100, Target: 200, Skill: 17090000}
	c.AddEffect(ts, Effect{Actor: hot.Actor, Target: hot.Target, Skill: hot.Skill, Amount: 3038, Kind: EffectDirect})
	c.AddEffect(ts.Add(2*time.Second), Effect{Actor: hot.Actor, Target: hot.Target, Skill: hot.Skill, Amount: 202, Kind: EffectTick})
	c.AddEffect(ts.Add(4*time.Second), Effect{Actor: hot.Actor, Target: hot.Target, Skill: hot.Skill, Amount: 202, Kind: EffectTick})
	c.AddEffect(ts, Effect{Actor: 100, Target: 100, Skill: 12340000, Amount: 2506, Kind: EffectDirect}) // drenaje sin ticks

	snap := c.Snapshot(ts.Add(4 * time.Second))
	if len(snap.Healing) != 1 || snap.Healing[0].Value != 202+202+2506 || snap.Healing[0].Hits != 3 {
		t.Fatalf("healing = %+v, want 2910 in 3 hits (pool retracted)", snap.Healing)
	}
	d := c.MemberDetailFor(ts, 0, snap.Healing[0].Key, MetricHealing)
	for _, s := range d.Skills {
		if s.ID == 17090000 && (s.Damage != 404 || s.TotalHits != 2) {
			t.Errorf("HoT skill = %+v, want 404 in 2 ticks", s)
		}
	}
}

// TestTakenOpensEncounter: si un mob golpea antes de que el grupo ataque, el
// daño recibido abre el encuentro y el primer golpe propio lo continúa.
func TestTakenOpensEncounter(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := NewCombat()
	c.SetIdentity(100, "Hero", true, 0, 29, 40)
	c.MarkNPC(900, 0)
	c.AddHit(t0, Hit{Actor: 900, Target: 100, Skill: 1_234_567, Damage: 30, HitType: 1, NPCSkill: true})
	c.AddHit(t0.Add(2*time.Second), Hit{Actor: 100, Target: 900, Skill: 111, Damage: 100, HitType: 1})

	snap := c.Snapshot(t0.Add(2 * time.Second))
	if len(snap.Taken) != 1 || snap.Taken[0].Value != 30 {
		t.Errorf("taken = %+v, want Hero with 30", snap.Taken)
	}
	if len(snap.Members) != 1 || snap.Members[0].Damage != 100 {
		t.Errorf("members = %+v, want Hero with 100 in the same encounter", snap.Members)
	}
	if hist := c.History(t0.Add(2 * time.Second)); len(hist) != 0 {
		t.Errorf("history = %+v, want a single encounter", hist)
	}
}

// TestTakenFromMobOutsideNPCSkillRange: un mob cuyo spawn no se vio y que usa un
// id de habilidad fuera del rango NPC sigue contando como daño recibido; un
// jugador ajeno no.
func TestTakenFromMobOutsideNPCSkillRange(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := newHealParty(t0)
	c.SetIdentity(300, "Stranger", false, 0, 29, 40)
	ts := t0.Add(time.Second)
	c.AddHit(ts, Hit{Actor: 777, Target: 200, Skill: 45_000_000, Damage: 40, HitType: 1})
	c.AddHit(ts, Hit{Actor: 300, Target: 200, Skill: 17_000_000, Damage: 55, HitType: 1})
	snap := c.Snapshot(ts)
	if len(snap.Taken) != 1 || snap.Taken[0].Name != "Tank" || snap.Taken[0].Value != 40 {
		t.Errorf("taken = %+v, want Tank with 40", snap.Taken)
	}
}

// TestSelfIDChangeLeavesOneSelf: al cambiar el id del jugador local, la entidad
// anterior deja de estar marcada como propia.
func TestSelfIDChangeLeavesOneSelf(t *testing.T) {
	c := NewCombat()
	c.SetSelfID(100)
	c.SetSelfID(200)
	c.SetIdentity(300, "Hero", true, 0, 29, 40)
	selfs := 0
	for _, e := range c.Entities() {
		if e.Self {
			selfs++
		}
	}
	if selfs != 1 {
		t.Errorf("entities marked self = %d, want 1", selfs)
	}
}
