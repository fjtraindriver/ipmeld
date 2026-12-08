package geo

import (
	"net/netip"
	"testing"
)

func TestParseRegion(t *testing.T) {
	// Real row shape (verified against the shipped xdb):
	// country|province|city|ISP|country code, "0" means empty.
	info := ParseRegion("中国|浙江省|杭州市|阿里|CN")
	if info.Country != "中国" || info.Province != "浙江省" || info.City != "杭州市" ||
		info.ISP != "阿里" || info.CountryCode != "CN" {
		t.Fatalf("unexpected parse: %+v", info)
	}
	info = ParseRegion("Venezuela|Apure|0|0|VE")
	if info.City != "" || info.ISP != "" || info.CountryCode != "VE" {
		t.Fatalf("unexpected parse: %+v", info)
	}
	// A row without a country code must not mistake the ISP for one.
	info = ParseRegion("美国|加利福尼亚州|山景城|Google LLC")
	if info.CountryCode != "" {
		t.Fatalf("ISP mistaken for country code: %+v", info)
	}
}

func TestMergeChinaPrefersIP2Region(t *testing.T) {
	res := Merge(netip.MustParseAddr("223.5.5.5"),
		&RegionInfo{CountryCode: "CN", Country: "中国", Province: "浙江省", City: "杭州市", ISP: "阿里巴巴"},
		&CityInfo{CountryCode: "CN", CountryEN: "China", RegionEN: "Zhejiang", CityEN: "Hangzhou", Latitude: 30.27, Longitude: 120.15, HasLatLon: true},
		&ASNInfo{Number: 37963, Org: "Alibaba"},
	)
	if res.City != "杭州市" || res.CityEN != "Hangzhou" || res.ISP != "阿里巴巴" ||
		res.ASN != 37963 || res.Source != "ip2region+dbip" || res.Conflict {
		t.Fatalf("unexpected merge: %+v", res)
	}
}

func TestMergeForeignPrefersDBIP(t *testing.T) {
	res := Merge(netip.MustParseAddr("8.8.8.8"),
		&RegionInfo{CountryCode: "US", Country: "美国", Province: "加利福尼亚州", City: "山景城"},
		&CityInfo{CountryCode: "US", CountryEN: "United States", CountryZH: "美国", RegionEN: "California", CityEN: "Mountain View", Latitude: 37.42, Longitude: -122.08, HasLatLon: true},
		&ASNInfo{Number: 15169, Org: "Google LLC"},
	)
	if res.City != "Mountain View" || res.Region != "California" || res.Country != "美国" ||
		res.Organization != "Google LLC" || res.Source != "dbip" || res.Conflict {
		t.Fatalf("unexpected merge: %+v", res)
	}
	if res.RegionEN != "California" || res.CityEN != "Mountain View" || res.CountryEN != "United States" {
		t.Fatalf("en fields not filled for foreign result: %+v", res)
	}
}

func TestMergeConflictAndPrivate(t *testing.T) {
	res := Merge(netip.MustParseAddr("1.2.3.4"),
		&RegionInfo{CountryCode: "CN", Country: "中国"},
		&CityInfo{CountryCode: "US", CountryEN: "United States"},
		nil,
	)
	if !res.Conflict {
		t.Fatalf("expected conflict: %+v", res)
	}
	res = Merge(netip.MustParseAddr("192.168.1.1"), nil, nil, nil)
	if !res.Private || res.Found {
		t.Fatalf("expected private result: %+v", res)
	}
}
