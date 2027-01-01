package panel

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/sagernet/bbolt"
)

// Certificates are the secrets of the panel's servers, made once and kept.
//
// Hysteria2 clients pin its self-signed certificate, which never changes. IKEv2 clients trust the
// CA once; the certificate it signs names the device's addresses and is made anew when they
// change. The CA can sign for private addresses and the one host of the internet alone, so that nobody with its key can
// pose as a website to those who trust it: another host needs another CA. The share page is served with a self-signed certificate of a key that never changes: the
// app pins the key (PageKeyHash), and the certificate is made anew as the addresses change and
// before it ends, as browsers refuse one that is valid for years.
type Certificates struct {
	Hysteria2Cert, Hysteria2Key string
	Hysteria2Pin                string // hex SHA-256 of the certificate
	CA                          string
	IKEv2Cert, IKEv2Key         string
	PageCert, PageKey           string
	PageKeyHash                 string // hex SHA-256 of the public key (SPKI)
	// Secret keys what is derived for each user: the page's address, the UUID, the Shadowsocks key.
	Secret string
	// VLESSPrivate and VLESSPublic are the X25519 keys of VLESS encryption (base64url).
	VLESSPrivate, VLESSPublic string
}

func (c *Certificates) derive(purpose string, user User) []byte {
	mac := hmac.New(sha256.New, []byte(c.Secret))
	mac.Write([]byte(purpose + "\x00" + user.ID + "\x00" + user.Password))
	return mac.Sum(nil)
}

// UUID is the user's VLESS id; a new password makes a new one, as it does for what follows.
func (c *Certificates) UUID(user User) string {
	id := uuid.FromBytesOrNil(c.derive("vless", user)[:16])
	id.SetVersion(4)
	id.SetVariant(uuid.VariantRFC9562)
	return id.String()
}

// SOCKSPassword is the user's password for the SOCKS and HTTP port, which sends it in the clear: it is not the one that opens
// the encrypted servers.
func (c *Certificates) SOCKSPassword(user User) string {
	return base64.RawURLEncoding.EncodeToString(c.derive("socks", user)[:15])
}

// ShadowsocksMethod is the method of the Shadowsocks server, whose keys are 16 bytes.
const ShadowsocksMethod = "2022-blake3-aes-128-gcm"

// ShadowsocksKey is the user's key, or the server's for no user.
func (c *Certificates) ShadowsocksKey(user User) string {
	return base64.StdEncoding.EncodeToString(c.derive("shadowsocks", user)[:16])
}

// VLESSDecryption and VLESSEncryption are the two ends of VLESS encryption; "random" leaves no
// header on the wire.
func (c *Certificates) VLESSDecryption() string {
	return "mlkem768x25519plus.random.600s." + c.VLESSPrivate
}

func (c *Certificates) VLESSEncryption() string {
	return "mlkem768x25519plus.random.0rtt." + c.VLESSPublic
}

// token is the unguessable part of the user's page address.
func (c *Certificates) token(user User) string {
	return base64.RawURLEncoding.EncodeToString(c.derive("page", user)[:16])
}

// certificate says what issue makes.
type certificate struct {
	name string
	// hosts are the IP addresses and names of the server
	hosts []string
	ca    bool
	// permitted is the one host beside the private addresses that a CA may sign for; empty for none
	permitted string
	years     int
	// key signs for itself when signer is nil
	key          crypto.Signer
	parent       *x509.Certificate
	parentSigner crypto.Signer
}

// LoadCertificates reads the certificates, making what is missing; hosts are the addresses and the
// name clients reach this device by, the last of them public, if any. Those of IKEv2 are made only with ikev2.
func LoadCertificates(hosts []string, public string, ikev2 bool) (certs Certificates, err error) {
	err = open(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(certsBucket)
		// pair reads the certificate and key called name, or makes them when usable says so
		pair := func(name string, usable func(string) bool, make func() (certificate, error)) (string, string, error) {
			cert, key := string(bucket.Get([]byte(name))), string(bucket.Get([]byte(name+"-key")))
			if cert != "" && key != "" && usable(cert) {
				return cert, key, nil
			}
			wanted, err := make()
			if err != nil {
				return "", "", err
			}
			if cert, key, err = issue(wanted); err != nil {
				return "", "", err
			}
			return cert, key, errors.Join(bucket.Put([]byte(name), []byte(cert)), bucket.Put([]byte(name+"-key"), []byte(key)))
		}
		always := func(string) bool { return true }
		current := func(cert string) bool { return covers(cert, hosts) }

		certs.Hysteria2Cert, certs.Hysteria2Key, err = pair("hysteria2", always, func() (certificate, error) {
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			return certificate{name: "Hiddify", hosts: []string{"hiddify.panel"}, years: 10, key: key}, err
		})
		if err != nil {
			return err
		}
		if err := loadIKEv2(&certs, hosts, public, ikev2, pair); err != nil {
			return err
		}
		certs.PageCert, certs.PageKey, err = pair("page", current, func() (certificate, error) {
			wanted := certificate{name: "Hiddify", hosts: hosts, years: 2}
			if stored := bucket.Get([]byte("page-key")); stored != nil {
				wanted.key, err = parseKey(string(stored))
			} else {
				wanted.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			}
			return wanted, err
		})
		if err != nil {
			return err
		}
		page, err := parse(certs.PageCert)
		if err != nil {
			return err
		}
		keyHash := sha256.Sum256(page.RawSubjectPublicKeyInfo)
		certs.PageKeyHash = hex.EncodeToString(keyHash[:])
		hysteria, err := parse(certs.Hysteria2Cert)
		if err != nil {
			return err
		}
		pin := sha256.Sum256(hysteria.Raw)
		certs.Hysteria2Pin = hex.EncodeToString(pin[:])

		random := func(name string) ([]byte, error) {
			if stored := bucket.Get([]byte(name)); len(stored) == 32 {
				return append([]byte(nil), stored...), nil
			}
			value := make([]byte, 32)
			if _, err := rand.Read(value); err != nil {
				return nil, err
			}
			return value, bucket.Put([]byte(name), value)
		}
		secret, err := random("secret")
		if err != nil {
			return err
		}
		certs.Secret = hex.EncodeToString(secret)
		private, err := random("vless")
		if err != nil {
			return err
		}
		key, err := ecdh.X25519().NewPrivateKey(private)
		if err != nil {
			return err
		}
		certs.VLESSPrivate = base64.RawURLEncoding.EncodeToString(private)
		certs.VLESSPublic = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
		return nil
	})
	return certs, err
}

// pairOf reads the certificate and key called name, or makes them when usable refuses them.
type pairOf func(name string, usable func(string) bool, make func() (certificate, error)) (string, string, error)

func loadIKEv2(certs *Certificates, hosts []string, public string, wanted bool, pair pairOf) (err error) {
	if !wanted {
		return nil
	}
	var caKey string
	certs.CA, caKey, err = pair("ca", func(cert string) bool { return limitedTo(cert, public) }, func() (certificate, error) {
		// RSA: the IKEv2 clients built into the systems all take it
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		return certificate{name: "Hiddify CA", ca: true, permitted: public, years: 10, key: key}, err
	})
	if err != nil {
		return err
	}
	certs.IKEv2Cert, certs.IKEv2Key, err = pair("ikev2", func(cert string) bool {
		leaf, err := parse(cert)
		ca, caErr := parse(certs.CA)
		return covers(cert, hosts) && err == nil && caErr == nil && leaf.CheckSignatureFrom(ca) == nil
	}, func() (certificate, error) {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return certificate{}, err
		}
		ca, err := parse(certs.CA)
		if err != nil {
			return certificate{}, err
		}
		signer, err := parseKey(caKey)
		return certificate{name: "Hiddify", hosts: hosts, years: 2, key: key, parent: ca, parentSigner: signer}, err
	})
	return err
}

// privateNetworks are what ownAddresses can be in, and a CA may sign for.
var privateNetworks = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}

// limit has the CA sign for the private networks and the host alone. Without a name of its own it gets one that does not
// exist: a kind of name that nothing is said about is free.
func limit(template *x509.Certificate, host string) {
	template.PermittedDNSDomainsCritical = true
	template.PermittedDNSDomains = []string{"hiddify.invalid"}
	for _, network := range privateNetworks {
		_, parsed, _ := net.ParseCIDR(network)
		template.PermittedIPRanges = append(template.PermittedIPRanges, parsed)
	}
	if ip := net.ParseIP(host); ip != nil {
		if short := ip.To4(); short != nil {
			ip = short
		}
		template.PermittedIPRanges = append(template.PermittedIPRanges, &net.IPNet{IP: ip, Mask: net.CIDRMask(len(ip)*8, len(ip)*8)})
	} else if host != "" {
		template.PermittedDNSDomains = []string{host}
	}
}

// limitedTo says whether the CA has the limits that limit sets for host. The ones of before had none.
func limitedTo(ca, host string) bool {
	has, err := parse(ca)
	if err != nil || !has.PermittedDNSDomainsCritical {
		return false
	}
	want := &x509.Certificate{}
	limit(want, host)
	same := func(a, b *net.IPNet) bool { return a.String() == b.String() }
	return slices.Equal(has.PermittedDNSDomains, want.PermittedDNSDomains) && slices.EqualFunc(has.PermittedIPRanges, want.PermittedIPRanges, same)
}

func parse(certificate string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(certificate))
	if block == nil {
		return nil, errors.New("panel: the stored certificate is not PEM")
	}
	return x509.ParseCertificate(block.Bytes)
}

func parseKey(key string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return nil, errors.New("panel: the stored key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	signer, ok := parsed.(crypto.Signer)
	if !ok {
		return nil, errors.New("panel: the stored key can not sign")
	}
	return signer, nil
}

// covers says whether the certificate is good for every host for another month.
func covers(certificate string, hosts []string) bool {
	leaf, err := parse(certificate)
	if err != nil || time.Now().AddDate(0, 1, 0).After(leaf.NotAfter) {
		return false
	}
	for _, host := range hosts {
		if leaf.VerifyHostname(host) != nil {
			return false
		}
	}
	return true
}

func issue(wanted certificate) (string, string, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", "", err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: wanted.name},
		NotBefore:    time.Now().Add(-48 * time.Hour),
		// Apple refuses a server certificate valid longer than 825 days
		NotAfter:              time.Now().AddDate(wanted.years, 0, 0),
		BasicConstraintsValid: true,
		IsCA:                  wanted.ca,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	if wanted.ca {
		template.KeyUsage = x509.KeyUsageCertSign
		limit(template, wanted.permitted)
	} else {
		template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
	for _, host := range wanted.hosts {
		if ip := net.ParseIP(host); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, host)
		}
	}
	parent, signer := wanted.parent, wanted.parentSigner
	if parent == nil {
		parent, signer = template, wanted.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, wanted.key.Public(), signer)
	if err != nil {
		return "", "", err
	}
	private, err := x509.MarshalPKCS8PrivateKey(wanted.key)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})), nil
}
