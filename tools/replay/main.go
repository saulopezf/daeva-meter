// Command replay pasa un log de captura del sniffer por el parser de aion2 e
// imprime las entidades resueltas y, para cada combate de la sesión, las tablas
// de daño, curación y daño recibido. Permite desarrollar y verificar la capa de
// protocolo sin el juego ni Npcap en marcha.
//
//	go run ./tools/replay captures/session-20261016-215243.txt
//	go run ./tools/replay -effects captures/session-20261024-015905.txt
//	go run ./tools/replay -skills -entities captures/...
package main

import (
	"bufio"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"time"

	"daeva-meter/aion2"
)

// lineRe reconoce cada línea del log de sesión escrita por app.writePayload:
//
//	+<segundos> <S2C|C2S> stream=<id> len=<n> <hex>
var lineRe = regexp.MustCompile(`^\+([0-9.]+) (S2C|C2S) stream=(\d+) len=(\d+) ([0-9a-f]+)$`)

func main() {
	showEffects := flag.Bool("effects", false, "vuelca cada efecto 05 38 decodificado")
	showSkills := flag.Bool("skills", false, "imprime el desglose por habilidad de cada fila")
	showEntities := flag.Bool("entities", false, "imprime las entidades resueltas")
	showRaw := flag.Bool("raw", false, "vuelca en hex cada frame 04 38 y 05 38 (con el segundo del log)")
	flag.Parse()
	path := flag.Arg(0)
	if path == "" {
		path = "captures/session-20261016-215243.txt"
	}

	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()

	combat := aion2.NewCombat()
	parser := aion2.NewParser(combat)
	var curSec float64
	if *showEffects {
		combat.OnEffect = func(e aion2.Effect, class string) {
			fmt.Printf("  +%.3f effect kind=%-2d %-7s actor=#%-8d target=#%-8d amount=%-8d %s\n",
				curSec, e.Kind, class, e.Actor, e.Target, e.Amount, skillLabel(e.Skill))
		}
	}
	if *showRaw {
		parser.OnPacket = func(pkt []byte) {
			// El opcode sigue al varint de longitud inicial.
			n := 0
			for n < len(pkt) && pkt[n]&0x80 != 0 {
				n++
			}
			n++
			if n+1 < len(pkt) && (pkt[n] == 0x04 || pkt[n] == 0x05) && pkt[n+1] == 0x38 {
				fmt.Printf("  raw +%.3f %x\n", curSec, pkt)
			}
		}
	}
	// Los tiempos del log son relativos, así que se usa una base fija.
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	var maxSec float64
	var lines, fed int
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	for sc.Scan() {
		lines++
		m := lineRe.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		sec, _ := strconv.ParseFloat(m[1], 64)
		if sec > maxSec {
			maxSec = sec
		}
		if m[2] != "S2C" {
			continue // solo interesa el sentido servidor->cliente
		}
		stream, _ := strconv.ParseInt(m[3], 10, 64)
		data, err := hex.DecodeString(m[5])
		if err != nil {
			continue
		}
		curSec = sec
		ts := base.Add(time.Duration(sec * float64(time.Second)))
		parser.Feed(stream, data, ts)
		fed++
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "scan:", err)
		os.Exit(1)
	}

	now := base.Add(time.Duration(maxSec * float64(time.Second)))
	cur := combat.Snapshot(now)

	fmt.Printf("file: %s (%d lines, %d S2C segments, %.1fs)\n", path, lines, fed, maxSec)
	fmt.Printf("self: #%d %q\n", cur.SelfID, cur.Self)
	fmt.Printf("party: %v\n", cur.Party)

	if *showEntities {
		fmt.Println("\n-- entities --")
		for _, e := range combat.Entities() {
			kind := "?"
			switch {
			case e.Self:
				kind = "SELF"
			case e.IsPlayer:
				kind = "PLAYER"
			case e.NPC:
				kind = "NPC"
			}
			cls, _ := aion2.ClassName(e.Class)
			owner := ""
			if e.Owner > 0 {
				owner = fmt.Sprintf(" owner=#%d", e.Owner)
			}
			npc := ""
			if e.NpcID > 0 {
				npc = fmt.Sprintf(" npc=%d", e.NpcID)
				if n := aion2.NpcName(e.NpcID); n != "" {
					npc += " " + n
				}
			}
			fmt.Printf("  #%-8d %-7s %-12s lvl=%-3d %s%s%s\n", e.ID, kind, cls, e.Level, e.Name, owner, npc)
		}
	}

	// Historial (del más antiguo al más reciente) más el encuentro en curso.
	hist := combat.History(now)
	var ids []int
	for i := len(hist) - 1; i >= 0; i-- {
		ids = append(ids, hist[i].ID)
	}
	if cur.ID != 0 && (len(ids) == 0 || ids[len(ids)-1] != cur.ID) {
		ids = append(ids, cur.ID)
	}

	var totDmg, totHeal, totTaken int64
	for _, id := range ids {
		snap := combat.SnapshotFor(now, id)
		title := "Fight"
		if snap.IsBoss {
			title = snap.Boss
		}
		fmt.Printf("\n=== encounter #%d %s (%.1fs, active=%v) ===\n", snap.ID, title, snap.Elapsed, snap.Active)
		fmt.Printf("  %-8s %-16s %-12s %10s %9s %6s %6s\n", "metric", "name", "class", "total", "per_s", "hits", "crits")
		for _, m := range snap.Members {
			totDmg += m.Damage
			fmt.Printf("  %-8s %-16s %-12s %10d %9.0f %6d %6d\n", "damage", m.Name, m.Class, m.Damage, m.DPS, m.Hits, m.Crits)
			printSkills(*showSkills, combat, now, id, m.Key, aion2.MetricDamage)
		}
		for _, m := range snap.Healing {
			totHeal += m.Value
			fmt.Printf("  %-8s %-16s %-12s %10d %9.0f %6d %6d\n", "healing", m.Name, m.Class, m.Value, m.PerSecond, m.Hits, m.Crits)
			printSkills(*showSkills, combat, now, id, m.Key, aion2.MetricHealing)
		}
		for _, m := range snap.Taken {
			totTaken += m.Value
			fmt.Printf("  %-8s %-16s %-12s %10d %9.0f %6d %6d\n", "taken", m.Name, m.Class, m.Value, m.PerSecond, m.Hits, m.Crits)
			printSkills(*showSkills, combat, now, id, m.Key, aion2.MetricTaken)
		}
	}
	fmt.Printf("\n-- totals: %d encounters, damage=%d healing=%d taken=%d --\n", len(ids), totDmg, totHeal, totTaken)
}

// printSkills imprime el desglose por habilidad de una fila si se pidió.
func printSkills(on bool, c *aion2.Combat, now time.Time, id int, key string, metric aion2.Metric) {
	if !on {
		return
	}
	md := c.MemberDetailFor(now, id, key, metric)
	for _, s := range md.Skills {
		src := ""
		if s.Source != "" {
			src = " <- " + s.Source
		}
		fmt.Printf("      %-30s %9d %5.1f%% %6d hits %4d crits%s\n", skillLabel(s.ID), s.Damage, s.Share, s.TotalHits, s.Crits, src)
	}
}

func skillLabel(id int) string {
	if n := aion2.SkillName(id); n != "" {
		return n
	}
	return fmt.Sprintf("Skill #%d", id)
}
