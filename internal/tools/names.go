package tools

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The rules below mirror the validators of the REST API v3.0. The API only
// says "Inconsistent parameters"; an exact reason lets a model correct itself.
const (
	apex           = "@"
	maxRecordName  = 63
	maxGeohostName = 128
	maxTargetName  = 128
	minRecordTTL   = 30
	minGeohostTTL  = 15
	maxTTL         = 86400
	maxTXTString   = 255
)

var (
	legalName = regexp.MustCompile(`^[0-9A-Za-z._-]+$`)
	legalZone = regexp.MustCompile(`^[0-9a-z.-]+$`)
)

func clean(s string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
}

// relative turns a name into the name used inside the zone. Models often give
// the full name where the API wants the short one.
func relative(name, zone string) string {
	name = clean(name)
	if name == "" || name == zone {
		return apex
	}
	return strings.TrimSuffix(name, "."+zone)
}

func absolute(name, zone string) string {
	switch {
	case name == apex || name == "":
		return zone
	case strings.HasSuffix(name, "."):
		return strings.TrimSuffix(name, ".")
	}
	return name + "." + zone
}

func inRange(what string, n, low, high int64) error {
	if n < low || n > high {
		return fmt.Errorf("%s must be between %d and %d, not %d", what, low, high, n)
	}
	return nil
}

func checkName(name string, limit int) error {
	if name == apex || name == "*" {
		return nil
	}
	s := strings.TrimPrefix(name, "*.")
	switch {
	case len(s) > limit:
		return fmt.Errorf("the name %q has %d characters, GSLB.me accepts %d", name, len(s), limit)
	case !legalName.MatchString(s):
		return fmt.Errorf("the name %q has characters that GSLB.me does not accept", name)
	case strings.Contains(s, "--"):
		return fmt.Errorf("the name %q contains \"--\", which GSLB.me does not accept (this includes internationalized names, xn--...)", name)
	case strings.Contains(s, "..") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "-") ||
		strings.HasSuffix(s, ".") || strings.HasSuffix(s, "-"):
		return fmt.Errorf("the name %q is not valid", name)
	}
	return nil
}

func checkZoneName(name string) error {
	if !strings.Contains(name, ".") || !legalZone.MatchString(name) || len(name) > 255 {
		return fmt.Errorf("%q is not a valid zone name, such as example.com", name)
	}
	return checkName(name, 255)
}

// checkHost checks a hostname in the value of a record, as it is stored.
func checkHost(host string, limit int) error {
	if host == apex {
		return nil
	}
	if len(host) > limit {
		return fmt.Errorf("the hostname %q has %d characters, the GSLB.me API accepts %d here; a geohost with this hostname as target accepts %d", host, len(host), limit, maxTargetName)
	}
	if ip := strings.TrimSuffix(host, "."); isAddress(ip) {
		return fmt.Errorf("%q is an IP address, a hostname is needed", ip)
	}
	s := strings.TrimPrefix(strings.TrimSuffix(host, "."), "*.")
	labels := strings.Split(s, ".")
	strict := len(labels) >= 2
	for _, l := range labels {
		if l == "" || len(l) > 63 || !legalName.MatchString(l) || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return fmt.Errorf("the hostname %q is not valid", host)
		}
		if strings.LastIndex(l, "_") > 0 {
			strict = false
		}
	}
	if !strict && strings.Contains(s, "--") {
		return fmt.Errorf("GSLB.me does not accept \"--\" in the hostname %q", host)
	}
	return nil
}

func isAddress(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

// checkTarget checks the address or alias of a geohost target.
func checkTarget(addr string) error {
	if ip, err := netip.ParseAddr(addr); err == nil {
		if !ip.Is4() {
			return fmt.Errorf("the target %q is an IPv6 address, geohosts accept IPv4 addresses and hostnames", addr)
		}
		return nil
	}
	if addr == apex || strings.HasPrefix(addr, "*") {
		return fmt.Errorf("the target %q is not valid", addr)
	}
	return checkName(addr, maxTargetName)
}

const recordTypes = "A, AAAA, ALIAS, CAA, CERT, CNAME, LOC, MX, NS, OPENPGPKEY, RP, SPF, SRV, SSHFP, TLSA, TXT"

// withDot marks a hostname as absolute. For GSLB.me a hostname without a final
// dot is relative to the zone: "lb.example.net" in the zone example.com would
// silently become lb.example.net.example.com.
func withDot(host string) string {
	if strings.Contains(host, ".") && !strings.HasSuffix(host, ".") {
		return host + "."
	}
	return host
}

func numbers(fields []string, limit uint64) bool {
	for _, f := range fields {
		if n, err := strconv.ParseUint(f, 10, 32); err != nil || n > limit {
			return false
		}
	}
	return true
}

// value checks the value of a record and returns it in the form to store.
func value(rtype, v string, maxHost int) (string, error) {
	if strings.ContainsAny(v, "\r\n\x00") {
		return "", errors.New("a record value cannot contain line breaks")
	}
	if v = strings.TrimSpace(v); v == "" {
		return "", errors.New("the record value is empty")
	}
	f := strings.Fields(v)
	switch rtype {
	case "A", "AAAA":
		ip, err := netip.ParseAddr(v)
		if err != nil || ip.Is4() != (rtype == "A") || ip.Zone() != "" {
			return "", fmt.Errorf("%q is not an address for a record of type %s", v, rtype)
		}
	case "CNAME", "ALIAS", "NS":
		v = strings.ToLower(withDot(v))
		return v, checkHost(v, maxHost)
	case "MX":
		if len(f) != 2 || !numbers(f[:1], 65535) {
			return "", fmt.Errorf("the MX value %q must be \"priority host\", such as \"10 mail.example.net.\"", v)
		}
		host := strings.ToLower(withDot(f[1]))
		if host == apex || strings.Contains(host, "_") || strings.Contains(host, "--") {
			return "", fmt.Errorf("GSLB.me does not accept %q as an MX host", f[1])
		}
		return f[0] + " " + host, checkHost(host, maxHost)
	case "SRV":
		if len(f) != 4 || !numbers(f[:3], 65535) {
			return "", fmt.Errorf("the SRV value %q must be \"priority weight port host\", such as \"10 5 443 srv.example.net.\"", v)
		}
		host := strings.ToLower(withDot(f[3]))
		if host == "." { // "no such service", RFC 2782
			return strings.Join(f, " "), nil
		}
		return strings.Join(f[:3], " ") + " " + host, checkHost(host, 255)
	case "CAA":
		if len(f) != 3 || !numbers(f[:1], 255) {
			return "", fmt.Errorf("the CAA value %q must be 'flag tag \"value\"', such as '0 issue \"letsencrypt.org\"'", v)
		}
		if tag := strings.ToLower(f[1]); tag != "issue" && tag != "issuewild" && tag != "iodef" {
			return "", fmt.Errorf("the CAA tag %q must be issue, issuewild or iodef", f[1])
		}
		return f[0] + " " + strings.ToLower(f[1]) + ` "` + strings.Trim(f[2], `"`) + `"`, nil
	case "SSHFP":
		if len(f) != 3 || !numbers(f[:2], 255) {
			return "", fmt.Errorf("the SSHFP value %q must be \"algorithm type fingerprint\"", v)
		}
	case "TLSA":
		if len(f) != 4 || !numbers(f[:3], 255) {
			return "", fmt.Errorf("the TLSA value %q must be \"usage selector type data\"", v)
		}
	case "TXT":
		return quoteTXT(v), nil
	case "SPF", "LOC", "RP", "CERT", "OPENPGPKEY":
	default:
		return "", fmt.Errorf("the record type %q is not supported by GSLB.me, use one of %s", rtype, recordTypes)
	}
	return v, nil
}

// quoteTXT puts a TXT value between quotes, in strings of at most 255
// characters. A value that is quoted already is only split if it is too long.
func quoteTXT(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if len(v) <= maxTXTString+2 || strings.Contains(v, `" "`) {
			return v
		}
		v = v[1 : len(v)-1]
	} else {
		v = strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), `"`, `\"`)
	}
	var out []string
	for len(v) > maxTXTString {
		n := maxTXTString
		// Do not cut a character in two.
		for !utf8.RuneStart(v[n]) {
			n--
		}
		// Do not separate a backslash from the character it escapes.
		if slashes := n - len(strings.TrimRight(v[:n], `\`)); slashes%2 == 1 {
			n--
		}
		out = append(out, `"`+v[:n]+`"`)
		v = v[n:]
	}
	return strings.Join(append(out, `"`+v+`"`), " ")
}

// comparisonKey returns a value in a form in which equal records are equal.
func comparisonKey(rtype, v string) string {
	switch rtype {
	case "TXT":
		return strings.ReplaceAll(quoteTXT(v), `" "`, "")
	case "AAAA":
		if ip, err := netip.ParseAddr(v); err == nil {
			return ip.String()
		}
	case "CNAME", "ALIAS", "NS", "MX", "SRV":
		return strings.ToLower(strings.Join(strings.Fields(v), " "))
	}
	return v
}

// resolvesTo returns the full name behind a value that is relative to the
// zone, or "" if the value says it all.
func resolvesTo(rtype, v, zone string) string {
	switch rtype {
	case "CNAME", "ALIAS", "NS", "MX", "SRV":
		f := strings.Fields(v)
		if len(f) > 0 && !strings.HasSuffix(f[len(f)-1], ".") {
			return absolute(f[len(f)-1], zone)
		}
	}
	return ""
}
