package aion2

import (
	"testing"
	"time"
)

// TestEmbeddedNpcCatalogIsValid comprueba que el catálogo embebido parsea sin
// errores y contiene los jefes y summons verificados en capturas reales.
func TestEmbeddedNpcCatalogIsValid(t *testing.T) {
	catalog, errs := parseNpcCatalog(npcCatalogJSON)
	for _, err := range errs {
		t.Errorf("catalog error: %v", err)
	}
	if len(catalog) < 10_000 {
		t.Errorf("catalog has %d NPCs, want the full table", len(catalog))
	}

	kromede, ok := NpcInfoFor(2320371)
	if !ok || kromede.Name != "Kromede's Desire" || !kromede.Boss || kromede.Instance != "Fire Temple (Conquest)" {
		t.Errorf("2320371 = %+v, want boss Kromede's Desire in Fire Temple (Conquest)", kromede)
	}
	if got := NpcName(2320311); got != "Red Spark Ignus" {
		t.Errorf("NpcName(2320311) = %q, want Red Spark Ignus", got)
	}
	// Bittercold Wind del Hechicero: summon de jugador sin nombre en la tabla.
	if s, ok := NpcInfoFor(2920655); !ok || !s.Summon {
		t.Errorf("2920655 = %+v, want a player summon", s)
	}
	if NpcName(1) != "" {
		t.Error("unknown id should have no name")
	}
}

// TestParseNpcCatalogRejectsInvalid comprueba la validación de entradas.
func TestParseNpcCatalogRejectsInvalid(t *testing.T) {
	data := []byte(`{"version":1,"npcs":[{"id":0,"name":"x"},{"id":5},{"id":6,"summon":true},{"id":7,"name":" Boss "}]}`)
	catalog, errs := parseNpcCatalog(data)
	if len(errs) != 2 {
		t.Errorf("errs = %v, want 2 (bad id, empty name)", errs)
	}
	if _, ok := catalog[6]; !ok {
		t.Error("nameless summon should be kept")
	}
	if catalog[7].Name != "Boss" {
		t.Errorf("name = %q, want trimmed Boss", catalog[7].Name)
	}
}

// TestParserReadsNpcID comprueba que el id de plantilla se lee del spawn 41 36
// con y sin nombre antes del npcId, y que da nombre al jefe.
func TestParserReadsNpcID(t *testing.T) {
	c := NewCombat()
	p := NewParser(c)
	// id 200 (c8 01), tipo 0c 22 (jefe), flag 00, npcId 2320371 = f3 67 23 00.
	boss := []byte{0x00, 0x41, 0x36, 0xc8, 0x01, 0x0c, 0x22, 0x00, 0xf3, 0x67, 0x23, 0x00, 0x00}
	boss[0] = byte(len(boss) + 3) // la longitud del frame cuenta 3 bytes más
	p.ConsumeStream(boss, time.Unix(1000, 0))
	if e := findEntity(t, c, 200); e.NpcID != 2320371 || !e.Boss || e.Name != "" {
		t.Fatalf("entity = %+v, want boss with npc 2320371 and no wire name", e)
	}

	// id 300 (ac 02), tipo 5f 00, flag 01 + "Namsum", npcId 2920651 = cb 90 2c 00.
	named := []byte{0x00, 0x41, 0x36, 0xac, 0x02, 0x5f, 0x00, 0x01, 0x06, 'N', 'a', 'm', 's', 'u', 'm', 0xcb, 0x90, 0x2c, 0x00, 0x00}
	named[0] = byte(len(named) + 3)
	p.ConsumeStream(named, time.Unix(1000, 0))
	if e := findEntity(t, c, 300); e.NpcID != 2920651 {
		t.Fatalf("entity = %+v, want npc 2920651 after the owner name", e)
	}

	c.SetSelfID(100)
	t0 := time.Unix(1001, 0)
	c.AddHit(t0, Hit{Actor: 100, Target: 200, Damage: 100, HitType: 1})
	if snap := c.Snapshot(t0); snap.Boss != "Kromede's Desire" {
		t.Errorf("boss = %q, want the catalog name", snap.Boss)
	}
}
