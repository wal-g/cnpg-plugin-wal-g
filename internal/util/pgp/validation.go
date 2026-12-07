/*
Copyright 2025 YANDEX LLC.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package pgp validates the OpenPGP keys supplied to WAL-G.
package pgp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// ValidatePrivateKey checks private key material, its passphrase and the ability
// to recover an encrypted session key. It does not reject expired recovery keys.
func ValidatePrivateKey(ctx context.Context, key, passphrase []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// WAL-G accepts literal backslash-n sequences in WALG_PGP_KEY as well.
	armored := strings.ReplaceAll(string(key), `\n`, "\n")
	entities, err := openpgp.ReadArmoredKeyRing(strings.NewReader(armored))
	if err != nil || len(entities) == 0 {
		return errors.New("pgpKey must contain a valid armored PGP private key")
	}
	hasDecryptionKey := false
	for _, entity := range entities {
		signature, _ := entity.PrimarySelfSignature()
		keys := []openpgp.Key{{PublicKey: entity.PrimaryKey, PrivateKey: entity.PrivateKey, SelfSignature: signature}}
		for _, subkey := range entity.Subkeys {
			keys = append(keys, openpgp.Key{PublicKey: subkey.PublicKey, PrivateKey: subkey.PrivateKey, SelfSignature: subkey.Sig})
		}
		for _, key := range keys {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := unlockPrivateKey(key.PrivateKey, passphrase); err != nil {
				return err
			}
			if !key.PublicKey.PubKeyAlgo.CanEncrypt() || key.SelfSignature == nil || !key.SelfSignature.FlagsValid ||
				(!key.SelfSignature.FlagEncryptCommunications && !key.SelfSignature.FlagEncryptStorage) {
				continue
			}
			if err := checkKeyPair(key.PublicKey, key.PrivateKey); err != nil {
				return errors.New("pgpKey cannot decrypt data encrypted with its public key")
			}
			hasDecryptionKey = true
		}
	}
	if !hasDecryptionKey {
		return errors.New("pgpKey must contain a private key usable for decryption")
	}
	return ctx.Err()
}

func unlockPrivateKey(key *packet.PrivateKey, passphrase []byte) error {
	if key == nil || key.Dummy() {
		return errors.New("pgpKey must include private key material for the primary key and subkeys")
	}
	if !key.Encrypted {
		return nil
	}
	if len(passphrase) == 0 {
		return errors.New("pgpKeyPassphrase is required for a protected private key")
	}
	if err := key.Decrypt(passphrase); err != nil {
		return errors.New("cannot unlock PGP private key; check pgpKeyPassphrase")
	}
	return nil
}

func checkKeyPair(public *packet.PublicKey, private *packet.PrivateKey) error {
	var sessionKey [32]byte
	if _, err := rand.Read(sessionKey[:]); err != nil {
		return err
	}
	// Test session-key recovery directly: openpgp.Encrypt selects recipients by
	// current validity, which would prevent using expired keys for old archives.
	var encrypted bytes.Buffer
	if err := packet.SerializeEncryptedKeyAEAD(&encrypted, public, packet.CipherAES256, false, sessionKey[:], nil); err != nil {
		return err
	}
	p, err := packet.Read(&encrypted)
	if err != nil {
		return err
	}
	encryptedKey, ok := p.(*packet.EncryptedKey)
	if !ok {
		return errors.New("unexpected PGP packet")
	}
	if err := encryptedKey.Decrypt(private, nil); err != nil {
		return err
	}
	if !bytes.Equal(sessionKey[:], encryptedKey.Key) {
		return errors.New("PGP session key mismatch")
	}
	return nil
}
