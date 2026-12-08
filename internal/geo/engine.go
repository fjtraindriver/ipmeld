package geo

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	"github.com/oschwald/maxminddb-golang/v2"
)

// Canonical data file names inside the data directory.
const (
	FileXDBv4  = "ip2region_v4.xdb"
	FileXDBv6  = "ip2region_v6.xdb"
	FileCityDB = "dbip-city-lite.mmdb"
	FileASNDB  = "dbip-asn-lite.mmdb"
	BackupDir  = "backup"
)

// DBInfo describes one loaded (or missing) database file for /v1/version.
type DBInfo struct {
	File         string     `json:"file"`
	Present      bool       `json:"present"`
	SizeBytes    int64      `json:"size_bytes,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at,omitempty"`
	DatabaseType string     `json:"database_type,omitempty"`
	BuildTime    *time.Time `json:"build_time,omitempty"`
}

// Engine holds all providers. It is immutable after Load returns, so it can
// be swapped atomically while requests are in flight.
type Engine struct {
	dir     string
	region  RegionProvider
	city    CityProvider
	asn     ASNProvider
	closers []func()
	infos   map[string]*DBInfo
}

func fileInfo(dir, name string) *DBInfo {
	info := &DBInfo{File: name}
	if st, err := os.Stat(filepath.Join(dir, name)); err == nil {
		info.Present = true
		info.SizeBytes = st.Size()
		info.UpdatedAt = st.ModTime()
	}
	return info
}

// Load builds an Engine from the data directory. The IPv4 xdb and the DB-IP
// City database are required; the IPv6 xdb and the ASN database are optional.
func Load(dir string) (*Engine, error) {
	e := &Engine{dir: dir, infos: map[string]*DBInfo{}}
	for _, name := range []string{FileXDBv4, FileXDBv6, FileCityDB, FileASNDB} {
		e.infos[name] = fileInfo(dir, name)
	}

	var missing []string

	v4, err := openXDB(dir, FileXDBv4, xdb.IPv4)
	if err != nil {
		missing = append(missing, fmt.Sprintf("%s (%v)", FileXDBv4, err))
	}
	v6, _ := openXDB(dir, FileXDBv6, xdb.IPv6) // optional
	e.region = &xdbRegionProvider{v4: v4, v6: v6}
	if v4 != nil {
		e.closers = append(e.closers, v4.Close)
	}
	if v6 != nil {
		e.closers = append(e.closers, v6.Close)
	}

	city, err := openCity(dir, FileCityDB)
	if err != nil {
		missing = append(missing, fmt.Sprintf("%s (%v)", FileCityDB, err))
	} else {
		e.city = city
		e.closers = append(e.closers, city.Close)
		e.infos[FileCityDB].DatabaseType = city.reader.Metadata.DatabaseType
		if epoch := city.reader.Metadata.BuildEpoch; epoch > 0 {
			bt := time.Unix(int64(epoch), 0)
			e.infos[FileCityDB].BuildTime = &bt
		}
	}

	if asn, err := openASN(dir, FileASNDB); err == nil { // optional
		e.asn = asn
		e.closers = append(e.closers, asn.Close)
		e.infos[FileASNDB].DatabaseType = asn.reader.Metadata.DatabaseType
		if epoch := asn.reader.Metadata.BuildEpoch; epoch > 0 {
			bt := time.Unix(int64(epoch), 0)
			e.infos[FileASNDB].BuildTime = &bt
		}
	}

	if len(missing) > 0 {
		e.Close()
		return nil, fmt.Errorf("required databases missing or unreadable: %s", strings.Join(missing, "; "))
	}
	return e, nil
}

// Lookup merges all providers for one IP.
func (e *Engine) Lookup(ip netip.Addr) *Result {
	ip = ip.Unmap()
	var region *RegionInfo
	var city *CityInfo
	var asn *ASNInfo
	if e.region != nil {
		region, _ = e.region.LookupRegion(ip)
	}
	if e.city != nil {
		city, _ = e.city.LookupCity(ip)
	}
	if e.asn != nil {
		asn, _ = e.asn.LookupASN(ip)
	}
	return Merge(ip, region, city, asn)
}

// Infos returns a snapshot of the database file metadata.
func (e *Engine) Infos() map[string]*DBInfo {
	out := make(map[string]*DBInfo, len(e.infos))
	for k, v := range e.infos {
		cp := *v
		out[k] = &cp
	}
	return out
}

func (e *Engine) Close() {
	for _, c := range e.closers {
		c()
	}
}

// --- ip2region adapter -------------------------------------------------

type xdbSearcher struct {
	mu       sync.Mutex // Search mutates an io counter; serialize calls.
	searcher *xdb.Searcher
}

func (s *xdbSearcher) Search(ip string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.searcher.Search(ip)
}

func (s *xdbSearcher) Close() { s.searcher.Close() }

func openXDB(dir, name string, version *xdb.Version) (*xdbSearcher, error) {
	path := filepath.Join(dir, name)
	buff, err := xdb.LoadContentFromFile(path)
	if err != nil {
		return nil, err
	}
	searcher, err := xdb.NewWithBuffer(version, buff)
	if err != nil {
		return nil, err
	}
	return &xdbSearcher{searcher: searcher}, nil
}

type xdbRegionProvider struct {
	v4, v6 *xdbSearcher
}

func (p *xdbRegionProvider) LookupRegion(ip netip.Addr) (*RegionInfo, bool) {
	s := p.v4
	if ip.Is6() {
		s = p.v6
	}
	if s == nil {
		return nil, false
	}
	raw, err := s.Search(ip.String())
	if err != nil || raw == "" {
		return nil, false
	}
	return ParseRegion(raw), true
}

// ParseRegion parses an ip2region result string. Fields are separated by
// "|": country|province|city|ISP|country code, with "0" meaning empty.
// Older/newer files may carry the country code as a 6th field or omit it;
// both shapes are handled.
func ParseRegion(raw string) *RegionInfo {
	fields := strings.Split(raw, "|")
	get := func(i int) string {
		if i >= len(fields) {
			return ""
		}
		v := strings.TrimSpace(fields[i])
		if v == "0" {
			return ""
		}
		return v
	}
	info := &RegionInfo{
		Country:  get(0),
		Province: get(1),
		City:     get(2),
		ISP:      get(3),
	}
	for _, i := range []int{5, 4} {
		if v := get(i); len(v) == 2 && v == strings.ToUpper(v) {
			info.CountryCode = v
			break
		}
	}
	return info
}

// --- DB-IP (MMDB) adapters ----------------------------------------------

type cityAdapter struct{ reader *maxminddb.Reader }

type cityRecord struct {
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
}

func openCity(dir, name string) (*cityAdapter, error) {
	r, err := maxminddb.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	return &cityAdapter{reader: r}, nil
}

func (a *cityAdapter) Close() { _ = a.reader.Close() }

func (a *cityAdapter) LookupCity(ip netip.Addr) (*CityInfo, bool) {
	res := a.reader.Lookup(ip)
	if !res.Found() {
		return nil, false
	}
	var rec cityRecord
	if err := res.Decode(&rec); err != nil {
		return nil, false
	}
	info := &CityInfo{
		CountryCode: rec.Country.ISOCode,
		CountryEN:   rec.Country.Names["en"],
		CountryZH:   rec.Country.Names["zh-CN"],
		CityEN:      rec.City.Names["en"],
		Latitude:    rec.Location.Latitude,
		Longitude:   rec.Location.Longitude,
	}
	if len(rec.Subdivisions) > 0 {
		info.RegionEN = rec.Subdivisions[0].Names["en"]
	}
	info.HasLatLon = info.Latitude != 0 || info.Longitude != 0
	return info, true
}

type asnAdapter struct{ reader *maxminddb.Reader }

type asnRecord struct {
	Number uint32 `maxminddb:"autonomous_system_number"`
	Org    string `maxminddb:"autonomous_system_organization"`
}

func openASN(dir, name string) (*asnAdapter, error) {
	r, err := maxminddb.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	return &asnAdapter{reader: r}, nil
}

func (a *asnAdapter) Close() { _ = a.reader.Close() }

func (a *asnAdapter) LookupASN(ip netip.Addr) (*ASNInfo, bool) {
	res := a.reader.Lookup(ip)
	if !res.Found() {
		return nil, false
	}
	var rec asnRecord
	if err := res.Decode(&rec); err != nil || rec.Number == 0 {
		return nil, false
	}
	return &ASNInfo{Number: rec.Number, Org: rec.Org}, true
}
