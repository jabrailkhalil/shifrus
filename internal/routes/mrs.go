package routes

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Decode only domain MRS v1 (MetaCubeX/mihomo). The bitmaps describe a
// breadth-first trie of reversed names. Bound both the decoded byte count
// and the total size of reconstructed hostnames (long shared suffixes).
const maxDecoded = 12 << 20

type domains map[string]bool

var smallSets struct {
	sync.Mutex
	next    int
	entries [4]struct {
		key [32]byte
		set domains
	}
}

func (d domains) contains(host string) bool {
	if d[host] {
		return true
	}
	for i := strings.IndexByte(host, '.'); i >= 0; i = strings.IndexByte(host, '.') {
		if d["+"+host[i:]] {
			return true
		}
		host = host[i+1:]
	}
	return false
}

func readMRS(buf []byte) domains {
	key := sha256.Sum256(buf)
	smallSets.Lock()
	for _, item := range smallSets.entries {
		if key == item.key && item.set != nil {
			smallSets.Unlock()
			return item.set
		}
	}
	smallSets.Unlock()
	z, err := zstd.NewReader(bytes.NewReader(buf), zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(maxDecoded))
	if err != nil {
		return nil
	}
	defer z.Close()
	raw, err := io.ReadAll(io.LimitReader(z, maxDecoded+1))
	if err != nil || len(raw) > maxDecoded {
		return nil
	}
	entries := decodeMRS(raw)
	if entries != nil && len(entries) < 12000 && len(raw) < 256<<10 {
		smallSets.Lock()
		entry := &smallSets.entries[smallSets.next]
		entry.key, entry.set = key, entries
		smallSets.next = (smallSets.next + 1) % len(smallSets.entries)
		smallSets.Unlock()
	}
	return entries
}
func decodeMRS(data []byte) domains {
	if len(data) < 22 || string(data[:5]) != "MRS\x01\x00" {
		return nil
	}
	count, skip := binary.BigEndian.Uint64(data[5:]), binary.BigEndian.Uint64(data[13:])
	if count == 0 || count > 250000 || skip > uint64(len(data)-22) || data[21+skip] != 1 {
		return nil
	}
	data = data[22+skip:]
	take := func(size int) []byte {
		if len(data) < 8 {
			return nil
		}
		n := binary.BigEndian.Uint64(data)
		data = data[8:]
		if n == 0 || n > uint64(len(data)/size) {
			return nil
		}
		b := data[:int(n)*size]
		data = data[len(b):]
		return b
	}
	leaves, bounds, labels := take(8), take(8), take(1)
	nodes := len(labels) + 1
	if len(data) != 0 || nodes < 2 || nodes > 1500000 || len(leaves)*8 < nodes-1 || len(bounds)*8 < 2*nodes-1 {
		return nil
	}
	bit := func(words []byte, i int) bool {
		return i/64 < len(words)/8 && (binary.BigEndian.Uint64(words[(i/64)*8:])>>(i%64))&1 != 0
	}
	parents := make([]int32, nodes)
	edge, pos := 0, 0
	set := make(domains)
	length := 0
	var scratch [256]byte
	for i := 0; i < nodes; i++ {
		if i > edge {
			return nil
		}
		if bit(leaves, i) {
			j, n := i, 0
			for j > 0 {
				if n == len(scratch) {
					return nil
				}
				scratch[n] = labels[j-1]
				j = int(parents[j])
				n++
			}
			length += n
			if n == 0 || length > maxDecoded || len(set) > 500000 {
				return nil
			}
			name := string(scratch[:n])
			if strings.ContainsAny(name, "*\x00") {
				return nil
			}
			set[name] = true
		}
		for !bit(bounds, pos) {
			edge++
			pos++
			if edge >= nodes {
				return nil
			}
			parents[edge] = int32(i)
		}
		pos++
	}
	if edge != len(labels) || uint64(len(set)) < count || uint64(len(set)) > count*2 {
		return nil
	}
	return set
}
