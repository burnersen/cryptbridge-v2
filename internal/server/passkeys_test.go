// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const passkeyName = "vault.example.org"

// farAway is a request as Caddy hands it on.
func farAway(host string) map[string]string {
	return map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "203.0.113.7", "Host": host, "Origin": "https://" + host}
}

// face plays the passkeys of a phone.
type face struct {
	t   *testing.T
	key *ecdsa.PrivateKey
	id  []byte
}

func newFace(t *testing.T) *face {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &face{t: t, key: key, id: make([]byte, 32)}
	if _, err := rand.Read(f.id); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *face) answer(kind, challenge string) m {
	f.t.Helper()
	client, err := json.Marshal(m{"type": kind, "challenge": challenge, "origin": "https://" + passkeyName})
	if err != nil {
		f.t.Fatal(err)
	}
	host := sha256.Sum256([]byte(passkeyName))
	a := m{"id": base64.RawURLEncoding.EncodeToString(f.id), "client": client}
	if kind == "webauthn.create" {
		data := append(append(host[:], 0x45, 0, 0, 0, 0), make([]byte, 16)...)
		data = append(binary.BigEndian.AppendUint16(data, uint16(len(f.id))), f.id...)
		a["data"] = append(data, 0xa0)
		if a["key"], err = x509.MarshalPKIXPublicKey(f.key.Public()); err != nil {
			f.t.Fatal(err)
		}
		return a
	}
	data := append(host[:], 0x05, 0, 0, 0, 0)
	sum := sha256.Sum256(client)
	signed := sha256.Sum256(append(append([]byte{}, data...), sum[:]...))
	a["data"] = data
	if a["signature"], err = ecdsa.SignASN1(rand.Reader, f.key, signed[:]); err != nil {
		f.t.Fatal(err)
	}
	return a
}

// farDevice carries the Secure cookies by hand: the test talks http.
func farDevice(d *device) (*device, map[string]string) {
	d = d.fresh()
	kept := map[string]string{}
	d.client.Jar = nil
	d.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		for k, v := range kept {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err == nil {
			for _, c := range resp.Cookies() {
				kept[c.Name] = c.Value
			}
		}
		return resp, err
	})
	return d, kept
}

// farServer is the page for other devices of p.
func farServer(t *testing.T, p *page, owner bool) *device {
	t.Helper()
	return newDevice(t, p, RemoteOptions{Hosts: []string{passkeyName, "203.0.113.1"}, TrustProxy: true, Owner: owner})
}

func TestPasskeys(t *testing.T) {
	p, _ := vaultPage(t)
	log := listen(p)
	if _, err := p.app.AddAccount("Anna", annaWords, false); err != nil {
		t.Fatal(err)
	}
	far := farAway(passkeyName)
	withoutOwner := farServer(t, p, false)
	server := farServer(t, p, true)
	anna, _ := farDevice(server)
	owner, _ := farDevice(server)
	anna.want(http.StatusOK, "/api/account/signin", m{"name": "Anna", "password": annaWords}, far)
	owner.want(http.StatusOK, "/api/owner/unlock", m{"password": master}, far)
	in := func(d *device, path string) bool {
		code, _ := d.do(http.MethodGet, path, nil, far)
		return code == http.StatusOK
	}
	begin := func(d *device, password string) string {
		t.Helper()
		return d.want(http.StatusOK, "/api/passkeys", m{"what": "begin", "password": password}, far)["challenge"].(string)
	}

	// Making one: the password again, over HTTPS, at a name.
	d, phone := anna, newFace(t)
	d.want(http.StatusForbidden, "/api/passkeys", m{"what": "begin", "password": "wrong words here"}, far)
	c := begin(d, annaWords)
	add := func(f *face, challenge, name string) m {
		return m{"what": "add", "name": name, "challenge": challenge, "answer": f.answer("webauthn.create", challenge)}
	}
	owner.want(http.StatusConflict, "/api/passkeys", add(phone, c, "Phone"), far) // given out to Anna, and used up by it
	d.want(http.StatusConflict, "/api/passkeys", add(phone, c, "Phone"), far)
	c = begin(d, annaWords)
	d.want(http.StatusOK, "/api/passkeys", add(phone, c, "Phone"), far)
	d.want(http.StatusConflict, "/api/passkeys", add(newFace(t), c, "Again"), far)
	c = begin(owner, master)
	master1 := newFace(t)
	owner.want(http.StatusOK, "/api/passkeys", add(master1, c, "Owner's phone"), far)

	// Signing in: no name, no password, and each one opens its own door.
	ask := func(d *device) string {
		t.Helper()
		return d.want(http.StatusOK, "/api/passkey", m{}, far)["challenge"].(string)
	}
	sign := func(f *face, c string) m { return m{"challenge": c, "answer": f.answer("webauthn.get", c)} }
	fresh, freshCookies := farDevice(server)
	c = ask(fresh)
	if a := fresh.want(http.StatusOK, "/api/passkey", sign(phone, c), far); a["owner"] != false || !in(fresh, "/api/vaults") || in(fresh, "/api/settings") {
		t.Fatalf("Anna by passkey: %v", a)
	}
	fresh.want(http.StatusUnauthorized, "/api/passkey", sign(phone, c), far) // counts once
	clear(freshCookies)
	if a := fresh.want(http.StatusOK, "/api/passkey", sign(master1, ask(fresh)), far); a["owner"] != true || !in(fresh, "/api/settings") {
		t.Fatalf("the owner by passkey: %v", a)
	}
	clear(freshCookies)
	fresh.want(http.StatusUnauthorized, "/api/passkey", sign(newFace(t), ask(fresh)), far)
	c = begin(d, annaWords) // one for making a passkey opens no door
	fresh.want(http.StatusUnauthorized, "/api/passkey", sign(phone, c), far)
	if n := log.refused(); n != 0 {
		t.Fatalf("fail2ban counts %d refused passkeys", n)
	}

	// Where passkeys do not work: without HTTPS, at an address of numbers,
	// and the owner's where the owner may not come in.
	plain := farAway(passkeyName)
	plain["X-Forwarded-Proto"], plain["Origin"] = "http", "http://"+passkeyName
	fresh.want(http.StatusConflict, "/api/passkey", m{}, plain)
	fresh.want(http.StatusConflict, "/api/passkey", m{}, farAway("203.0.113.1"))
	closed, _ := farDevice(withoutOwner)
	closed.want(http.StatusUnauthorized, "/api/passkey", sign(master1, ask(closed)), far)
	closed.want(http.StatusOK, "/api/passkey", sign(phone, ask(closed)), far)

	// The page knows whether to offer it; keys never leave the program.
	if _, body := fresh.do(http.MethodGet, "/api/state", nil, far); !strings.Contains(string(body), `"passkeys":true`) {
		t.Fatalf("state: %s", body)
	}
	_, body := d.do(http.MethodGet, "/api/second", nil, far)
	var st struct {
		Passkeys []map[string]any `json:"passkeys"`
	}
	if err := json.Unmarshal(body, &st); err != nil || len(st.Passkeys) != 1 || st.Passkeys[0]["name"] != "Phone" || st.Passkeys[0]["key"] != nil {
		t.Fatalf("%v %s", err, body)
	}

	// Deleted: whoever came in with it is out, this device stays.
	in2, _ := farDevice(server)
	in2.want(http.StatusOK, "/api/passkey", sign(phone, ask(in2)), far)
	d.want(http.StatusOK, "/api/passkeys", m{"what": "remove", "id": st.Passkeys[0]["id"]}, far)
	if in(in2, "/api/vaults") || !in(d, "/api/vaults") || !in(owner, "/api/settings") {
		t.Fatal("after deleting a passkey")
	}
	in2.want(http.StatusUnauthorized, "/api/passkey", sign(phone, ask(in2)), far)

	// With the second step on, making one needs a code.
	_, spare := owner.setUp(master, far)
	owner.want(http.StatusBadRequest, "/api/passkeys", m{"what": "begin", "password": master}, far)
	owner.want(http.StatusForbidden, "/api/passkeys", m{"what": "begin", "password": master, "code": "000000000"}, far)
	owner.want(http.StatusOK, "/api/passkeys", m{"what": "begin", "password": master, "code": spare[0]}, far)
	// And the passkey alone is enough: device and face are two steps.
	clear(freshCookies)
	fresh.want(http.StatusOK, "/api/passkey", sign(master1, ask(fresh)), far)

	// Not opened yet since the start: a passkey decrypts nothing.
	locked, _ := farDevice(farServer(t, start(t), true))
	locked.want(http.StatusServiceUnavailable, "/api/passkey", m{}, far)
}
