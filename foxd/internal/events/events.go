// Package events : suit une commande qui écrit une ligne par événement (pactl subscribe pour le son, udevadm
// monitor pour les écrans), à la place d'une interrogation périodique. La commande est relancée si elle s'arrête.
package events

import (
	"bufio"
	"context"
	"os/exec"
	"time"
)

// Follow lance name args et envoie un signal sur le canal renvoyé pour chaque ligne écrite que keep accepte
// (nil : toutes), sans bloquer : plusieurs lignes rapprochées ne font qu'un signal en attente. Commande
// absente : nil (l'appelant garde son interrogation périodique).
func Follow(ctx context.Context, keep func(line string) bool, name string, args ...string) <-chan struct{} {
	if _, err := exec.LookPath(name); err != nil {
		return nil
	}
	ch := make(chan struct{}, 1)
	go Restart(ctx, func() {
		cmd := exec.CommandContext(ctx, name, args...)
		out, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				if keep != nil && !keep(sc.Text()) {
					continue
				}
				select {
				case ch <- struct{}{}:
				default:
				}
			}
			_ = cmd.Wait()
		}
	})
	return ch
}

// Restart relance run (un programme de surveillance qui tourne longtemps) jusqu'à l'annulation de ctx.
// Après un échec rapide, l'attente double (5 s, 10 s… jusqu'à 5 min) : un programme absent ou cassé n'est
// pas relancé toutes les 5 s sans fin ; elle revient à 5 s dès qu'il a tenu une minute.
func Restart(ctx context.Context, run func()) {
	wait := 5 * time.Second
	for ctx.Err() == nil {
		start := time.Now()
		run()
		if time.Since(start) > time.Minute {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 5*time.Minute)
	}
}

// Settle attend que les événements cessent (quiet sans nouveau signal), au plus max : une rafale ne fait
// qu'une mise à jour, et un flot continu n'en retarde aucune plus de max.
func Settle(ch <-chan struct{}, quiet, max time.Duration) {
	deadline := time.After(max)
	t := time.NewTimer(quiet)
	defer t.Stop()
	for {
		select {
		case <-ch:
			if !t.Stop() {
				<-t.C
			}
			t.Reset(quiet)
		case <-t.C:
			return
		case <-deadline:
			return
		}
	}
}
