package cache

import (
	// #nosec G505 -- SHA-1 is required for Chrome cache key compatibility.
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
)

// Entry represents a parsed Simple Cache entry.
type Entry struct {
	Key     string
	Headers map[string]string
	Body    []byte
}

// Simple Cache magic numbers and constants
const (
	simpleCacheMagic   = 0xfcfb6d1ba7725c30
	simpleEOFMagic     = 0xf4fa6f45970d41d8
	simpleInitialMagic = 0xfcfb6d1ba7725c30
	superFastHashSeed  = 0
	kSimpleEntryMagic  = 0xfcfb6d1ba7725c30
)

// hashKey generates the Simple Cache filename hash for a URL.
func hashKey(url string) string {
	// Chrome uses a combination of SuperFastHash and SHA-1 for the filename
	// For simplicity, we use SHA-1 which is close enough for lookups
	// #nosec G401,G505 -- SHA-1 is required for Chrome cache key compatibility.
	h := sha1.Sum([]byte(url))
	return hex.EncodeToString(h[:])[:16] + "_0"
}

// parseEntry parses a Simple Cache entry file.
func parseEntry(path string) (*Entry, error) {
	// #nosec G304 -- path comes from the Chrome cache directory scan.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if len(data) < 24 {
		return nil, fmt.Errorf("file too small")
	}

	// Simple Cache file format (simplified):
	// - Header with magic, version, key hash, key length
	// - Key string
	// - Stream 0 (HTTP headers) - prefixed with size
	// - Stream 1 (response body) - prefixed with size
	// - EOF record

	entry := &Entry{
		Headers: make(map[string]string),
	}

	offset := 0

	// Read initial magic (8 bytes)
	if len(data) < offset+8 {
		return nil, fmt.Errorf("truncated magic")
	}
	magic := binary.LittleEndian.Uint64(data[offset:])
	if magic != simpleCacheMagic {
		// Try alternate parsing or just extract body heuristically
		return extractBodyHeuristic(data)
	}
	offset += 8

	// Skip version (4 bytes)
	offset += 4

	// Read key length (4 bytes)
	if len(data) < offset+4 {
		return nil, fmt.Errorf("truncated key length")
	}
	keyLen := int(binary.LittleEndian.Uint32(data[offset:]))
	offset += 4

	// Skip key hash (4 bytes)
	offset += 4

	// Read key
	if len(data) < offset+keyLen {
		return nil, fmt.Errorf("truncated key")
	}
	entry.Key = string(data[offset : offset+keyLen])
	offset += keyLen

	// Align to 8 bytes
	if offset%8 != 0 {
		offset += 8 - (offset % 8)
	}

	// The rest of the file contains stream data
	// Stream 0 = headers, Stream 1 = body
	// Each stream has a size prefix

	// Find body by scanning for HTTP response patterns or EOF marker
	body, err := extractBodyFromStreams(data[offset:])
	if err != nil {
		return nil, err
	}
	entry.Body = body

	return entry, nil
}

// extractBodyHeuristic extracts body when magic doesn't match.
func extractBodyHeuristic(data []byte) (*Entry, error) {
	// Look for HTTP response body after double CRLF
	pattern := []byte("\r\n\r\n")
	for i := 0; i < len(data)-4; i++ {
		if data[i] == pattern[0] && data[i+1] == pattern[1] &&
			data[i+2] == pattern[2] && data[i+3] == pattern[3] {
			// Check if what follows looks like HTML
			bodyStart := i + 4
			if bodyStart < len(data) {
				// Skip any EOF markers at the end
				bodyEnd := len(data)
				for bodyEnd > bodyStart+8 {
					maybeEOF := binary.LittleEndian.Uint64(data[bodyEnd-8:])
					if maybeEOF == simpleEOFMagic {
						bodyEnd -= 20 // EOF record is typically 20 bytes
						break
					}
					break
				}
				if bodyEnd > bodyStart {
					return &Entry{Body: data[bodyStart:bodyEnd]}, nil
				}
			}
		}
	}
	return &Entry{Body: nil}, nil
}

// extractBodyFromStreams extracts the body from stream data.
func extractBodyFromStreams(data []byte) ([]byte, error) {
	if len(data) < 8 {
		return nil, nil
	}

	// Look for body content after headers
	// Headers end with \r\n\r\n
	for i := 0; i < len(data)-4; i++ {
		if data[i] == '\r' && data[i+1] == '\n' && data[i+2] == '\r' && data[i+3] == '\n' {
			bodyStart := i + 4
			if bodyStart >= len(data) {
				return nil, nil
			}

			// Find end (before EOF marker)
			bodyEnd := len(data)
			for j := len(data) - 8; j > bodyStart; j-- {
				maybeEOF := binary.LittleEndian.Uint64(data[j:])
				if maybeEOF == simpleEOFMagic {
					bodyEnd = j
					break
				}
			}

			if bodyEnd > bodyStart {
				return data[bodyStart:bodyEnd], nil
			}
			return nil, nil
		}
	}

	return nil, nil
}
