// Package geo merges ip2region (accurate for China) and DB-IP Lite
// (accurate for the rest of the world) into one lookup result.
package geo

import "net/netip"

// RegionInfo is the normalized output of ip2region.
// Names are Chinese; ISP is only meaningful for Chinese IPs.
type RegionInfo struct {
	CountryCode string
	Country     string
	Province    string
	City        string
	ISP         string
}

// CityInfo is the normalized output of the DB-IP City Lite database.
type CityInfo struct {
	CountryCode string
	CountryEN   string
	CountryZH   string
	RegionEN    string
	CityEN      string
	Latitude    float64
	Longitude   float64
	HasLatLon   bool
}

// ASNInfo is the normalized output of the DB-IP ASN Lite database.
type ASNInfo struct {
	Number uint32
	Org    string
}

type RegionProvider interface {
	LookupRegion(ip netip.Addr) (*RegionInfo, bool)
}

type CityProvider interface {
	LookupCity(ip netip.Addr) (*CityInfo, bool)
}

type ASNProvider interface {
	LookupASN(ip netip.Addr) (*ASNInfo, bool)
}

// Result is the merged answer returned by the HTTP API.
type Result struct {
	IP           string  `json:"ip"`
	Found        bool    `json:"found"`
	Private      bool    `json:"private"`
	CountryCode  string  `json:"country_code,omitempty"`
	Country      string  `json:"country,omitempty"`
	CountryEN    string  `json:"country_en,omitempty"`
	Region       string  `json:"region,omitempty"`
	RegionEN     string  `json:"region_en,omitempty"`
	City         string  `json:"city,omitempty"`
	CityEN       string  `json:"city_en,omitempty"`
	ISP          string  `json:"isp,omitempty"`
	ASN          uint32  `json:"asn,omitempty"`
	Organization string  `json:"organization,omitempty"`
	Latitude     float64 `json:"latitude,omitempty"`
	Longitude    float64 `json:"longitude,omitempty"`
	Source       string  `json:"source"`
	Conflict     bool    `json:"conflict"`
}

// Merge applies the arbitration rules to the raw provider outputs:
//
//   - Chinese IPs (ip2region says CN): ip2region wins for country/region/
//     city/ISP; DB-IP only supplements English names and coordinates.
//   - Other IPs: DB-IP wins for country/region/city/coordinates; ip2region
//     is only a fallback for fields DB-IP leaves empty.
//   - ASN/organization always come from DB-IP ASN Lite.
//   - Conflict reports that the two sources disagree on the country.
func Merge(ip netip.Addr, region *RegionInfo, city *CityInfo, asn *ASNInfo) *Result {
	res := &Result{IP: ip.String(), Source: "none"}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		res.Private = true
		return res
	}
	if region == nil && city == nil && asn == nil {
		return res
	}
	res.Found = true

	if region != nil && city != nil &&
		region.CountryCode != "" && city.CountryCode != "" &&
		region.CountryCode != city.CountryCode {
		res.Conflict = true
	}

	china := region != nil && (region.CountryCode == "CN" || region.Country == "中国")
	switch {
	case china:
		res.CountryCode = region.CountryCode
		res.Country = region.Country
		res.Region = region.Province
		res.City = region.City
		res.ISP = region.ISP
		res.Source = "ip2region"
		if city != nil && city.CountryCode == "CN" {
			res.CountryEN = city.CountryEN
			res.RegionEN = city.RegionEN
			res.CityEN = city.CityEN
			res.Source = "ip2region+dbip"
		}
	case city != nil:
		res.CountryCode = city.CountryCode
		res.Country = city.CountryZH
		if res.Country == "" {
			res.Country = city.CountryEN
		}
		res.CountryEN = city.CountryEN
		res.Region = city.RegionEN
		res.RegionEN = city.RegionEN
		res.City = city.CityEN
		res.CityEN = city.CityEN
		res.Source = "dbip"
		if region != nil {
			if res.Region == "" {
				res.Region = region.Province
			}
			if res.City == "" {
				res.City = region.City
			}
			if res.CountryCode == "" {
				res.CountryCode = region.CountryCode
			}
			if res.Country == "" {
				res.Country = region.Country
			}
		}
	default: // only ip2region has data, non-China IP
		res.CountryCode = region.CountryCode
		res.Country = region.Country
		res.Region = region.Province
		res.City = region.City
		res.ISP = region.ISP
		res.Source = "ip2region"
	}

	if city != nil && city.HasLatLon {
		res.Latitude = city.Latitude
		res.Longitude = city.Longitude
	}
	if asn != nil {
		res.ASN = asn.Number
		res.Organization = asn.Org
	}
	return res
}
