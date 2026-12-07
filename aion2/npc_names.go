package aion2

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// npcCatalogJSON es el catálogo de NPC embebido en el ejecutable: nombre en
// inglés por id de plantilla (el u32 del spawn 41 36), si es jefe y de qué
// instancia, y si es un summon de jugador. El archivo se edita a mano en el
// repositorio y hay que recompilar para que llegue al .exe.
//
//go:embed npc_catalog.json
var npcCatalogJSON []byte

// NpcInfo es una entrada del catálogo de NPC. Name puede estar vacío en los
// summons de jugador sin nombre conocido.
type NpcInfo struct {
	ID       int    `json:"id"`
	Name     string `json:"name,omitempty"`
	Boss     bool   `json:"boss,omitempty"`
	Instance string `json:"instance,omitempty"`
	Summon   bool   `json:"summon,omitempty"`
}

type npcCatalog struct {
	Version int       `json:"version"`
	Source  string    `json:"source"`
	Npcs    []NpcInfo `json:"npcs"`
}

// npcByID se construye una sola vez al arrancar y después es de solo lectura.
var npcByID = loadEmbeddedNpcCatalog()

func loadEmbeddedNpcCatalog() map[int]NpcInfo {
	catalog, errs := parseNpcCatalog(npcCatalogJSON)
	for _, err := range errs {
		log.Printf("[npcs] %v", err)
	}
	return catalog
}

// parseNpcCatalog parsea y valida el catálogo. Una entrada inválida no impide
// usar las demás.
func parseNpcCatalog(data []byte) (map[int]NpcInfo, []error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var doc npcCatalog
	if err := json.Unmarshal(data, &doc); err != nil {
		return map[int]NpcInfo{}, []error{fmt.Errorf("decode npc catalog: %w", err)}
	}

	byID := make(map[int]NpcInfo, len(doc.Npcs))
	var errs []error
	for i, npc := range doc.Npcs {
		npc.Name = strings.TrimSpace(npc.Name)
		if npc.ID <= 0 {
			errs = append(errs, fmt.Errorf("npcs[%d]: invalid id %d", i, npc.ID))
			continue
		}
		if npc.Name == "" && !npc.Summon {
			errs = append(errs, fmt.Errorf("npcs[%d] (id %d): empty name", i, npc.ID))
			continue
		}
		if _, ok := byID[npc.ID]; ok {
			errs = append(errs, fmt.Errorf("npcs[%d]: duplicate id %d", i, npc.ID))
		}
		byID[npc.ID] = npc
	}
	return byID, errs
}

// NpcInfoFor busca un NPC por su id de plantilla.
func NpcInfoFor(id int) (NpcInfo, bool) {
	npc, ok := npcByID[id]
	return npc, ok
}

// NpcName devuelve el nombre en inglés de un NPC o "" si no se conoce.
func NpcName(id int) string {
	return npcByID[id].Name
}
