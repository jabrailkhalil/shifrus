package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// User-requested, process names and counts only. No DNS, service name
// resolution, background monitoring, command lines or remote addresses in UI.
func visibleConnections(raw []byte) (connectionSummary, error) {
	names := map[uint32]string{}
	counts := map[uint32]int{}
	var pid uint32
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			n, err := strconv.ParseUint(line[1:], 10, 32)
			if err != nil {
				return connectionSummary{}, err
			}
			pid = uint32(n)
		case 'c':
			names[pid] = line[1:]
		case 'n':
			_, peer, ok := strings.Cut(line[1:], "->")
			if !ok || pid == 0 {
				continue
			}
			ap, err := netip.ParseAddrPort(peer)
			if err != nil {
				continue
			}
			ip := ap.Addr().Unmap()
			if ip.IsGlobalUnicast() && !ip.IsPrivate() && !carrierNAT.Contains(ip) {
				counts[pid]++
			}
		}
	}
	return connectionSummary{Apps: groupConnections(counts, func(id uint32) string { return names[id] }), Partial: true}, scanner.Err()
}

func snapshotConnections() (connectionSummary, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-iTCP", "-sTCP:ESTABLISHED", "-Fpcn")
	raw, err := cmd.Output()
	// lsof returns one for no matches. Do not mask actual access errors.
	var e *exec.ExitError
	if err != nil && !(errors.As(err, &e) && e.ExitCode() == 1 && len(raw) == 0 && len(e.Stderr) == 0) {
		return connectionSummary{}, errors.New("connection list unavailable")
	}
	return visibleConnections(raw)
}
