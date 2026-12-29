package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"shifrus/internal/updater"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "keygen":
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fatalf("generate key: %v", err)
		}
		fmt.Printf("PUBLIC_KEY=%s\n", base64.StdEncoding.EncodeToString(pub))
		fmt.Printf("PRIVATE_KEY=%s\n", base64.StdEncoding.EncodeToString(priv.Seed()))

	case "sign":
		if len(os.Args) != 4 {
			usage()
			os.Exit(2)
		}
		inPath := os.Args[2]
		outPath := os.Args[3]

		priv, err := loadPrivateKey(os.Getenv("RELEASE_SIGNING_KEY"))
		if err != nil {
			fatalf("load RELEASE_SIGNING_KEY: %v", err)
		}

		expectedPub, err := updater.PublicKey()
		if err != nil {
			fatalf("embedded public key invalid: %v", err)
		}
		derivedPub := priv.Public().(ed25519.PublicKey)
		if !derivedPub.Equal(expectedPub) {
			fatalf("RELEASE_SIGNING_KEY public key (%s) does not match embedded updater public key (%s)",
				base64.StdEncoding.EncodeToString(derivedPub),
				base64.StdEncoding.EncodeToString(expectedPub),
			)
		}

		data, err := os.ReadFile(inPath)
		if err != nil {
			fatalf("read %s: %v", inPath, err)
		}
		sig := ed25519.Sign(priv, data)
		if !ed25519.Verify(expectedPub, data, sig) {
			fatalf("self-verification of signature failed")
		}
		encoded := base64.StdEncoding.EncodeToString(sig) + "\n"
		if err := os.WriteFile(outPath, []byte(encoded), 0o644); err != nil {
			fatalf("write %s: %v", outPath, err)
		}

	case "verify":
		if len(os.Args) != 4 {
			usage()
			os.Exit(2)
		}
		data, err := os.ReadFile(os.Args[2])
		if err != nil {
			fatalf("read %s: %v", os.Args[2], err)
		}
		sigText, err := os.ReadFile(os.Args[3])
		if err != nil {
			fatalf("read %s: %v", os.Args[3], err)
		}
		pub, err := updater.PublicKey()
		if err != nil {
			fatalf("embedded public key invalid: %v", err)
		}
		if err := updater.VerifySignature(pub, data, sigText); err != nil {
			fatalf("verify failed: %v", err)
		}
		fmt.Println("OK")

	default:
		usage()
		os.Exit(2)
	}
}

func loadPrivateKey(raw string) (ed25519.PrivateKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("environment variable RELEASE_SIGNING_KEY is empty")
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	switch len(decoded) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(decoded), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(decoded), nil
	default:
		return nil, fmt.Errorf("unexpected key length %d bytes (want %d or %d)", len(decoded), ed25519.SeedSize, ed25519.PrivateKeySize)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, "  release-sign keygen")
	fmt.Fprintln(os.Stderr, "  release-sign sign <input-file> <sig-file>")
	fmt.Fprintln(os.Stderr, "  release-sign verify <input-file> <sig-file>")
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}
