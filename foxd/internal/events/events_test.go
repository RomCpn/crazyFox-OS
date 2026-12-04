package events

import (
	"context"
	"testing"
	"time"
)

func TestFollow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Follow(ctx, func(l string) bool { return l == "deux" }, "sh", "-c", "echo un; echo deux; sleep 10")
	if ch == nil {
		t.Fatal("sh introuvable")
	}
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("aucun événement")
	}
	Settle(ch, 50*time.Millisecond, time.Second)
	if Follow(ctx, nil, "commande-absente-crazyfox") != nil {
		t.Fatal("commande absente : nil attendu")
	}
}
