package main

import (
	"bytes"
	"context"
	"os/exec"
	"time"

	"routevpn/internal/tunnel"
)

func checkProfile(ctx context.Context, core, profile string, allowIPv6 bool) string {
	probe, err := newProbe()
	if err != nil {
		return "offline-local"
	}
	cfg, err := tunnel.ProfileCheck(profile, allowIPv6, probe)
	if err != nil {
		return "invalid"
	}
	signals := &coreSignals{}
	cmd := exec.CommandContext(ctx, core, "run", "-c", "stdin", "--disable-color")
	cmd.Stdin = bytes.NewReader(cfg)
	cmd.Stdout, cmd.Stderr = signals, signals
	setGroup(cmd)
	if cmd.Start() != nil {
		return "unavailable"
	}
	exit := make(chan struct{})
	go func() { cmd.Wait(); close(exit) }()
	defer func() {
		cmd.Process.Kill()
		<-exit
	}()
	client := probeClient(probe)
	// Wait only for the core to start. Do not retry failed remote probes.
	readyBy := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return "offline-timeout"
		case <-exit:
			return "unavailable"
		case <-time.After(100 * time.Millisecond):
		}
		code := checkVPN(ctx, client)
		if code != "offline-local" || time.Now().After(readyBy) {
			return signals.explain(code)
		}
	}
}
