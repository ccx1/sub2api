package tlsfingerprint

import utls "github.com/refraction-networking/utls"

// CPSCompatibilityProfile 适配 CPS a51c4cd6 的公开 ClientHello 测试向量。
// HTTP 对应 Linux native-tls，WS 对应 rustls/aws-lc；仍使用 Go/uTLS，
// 不等同于替换 TLS 引擎，也不覆盖系统信任或代理连接策略。
func CPSCompatibilityProfile(transport string) *Profile {
	p := &Profile{
		SupportedVersions: []uint16{utls.VersionTLS13, utls.VersionTLS12},
		PointFormats:      []uint16{0}, PSKModes: []uint16{1},
		KeyShareGroups: []uint16{uint16(utls.X25519MLKEM768), uint16(utls.X25519)},
	}
	switch transport {
	case "http":
		p.Name = "CPS HTTP native-tls compatibility (Go/uTLS)"
		p.CipherSuites = []uint16{4866, 4867, 4865, 49196, 49200, 159, 52393, 52392, 52394, 49195, 49199, 158, 49188, 49192, 107, 49187, 49191, 103, 49162, 49172, 57, 49161, 49171, 51, 157, 156, 61, 60, 53, 47}
		p.Extensions = []uint16{65281, 0, 11, 10, 35, 22, 23, 13, 43, 45, 51}
		p.Curves = []uint16{4588, 29, 23, 30, 24, 25, 256, 257}
		p.SignatureAlgorithms = []uint16{2309, 2310, 2308, 1027, 1283, 1539, 2055, 2056, 2074, 2075, 2076, 2057, 2058, 2059, 2052, 2053, 2054, 1025, 1281, 1537, 771, 769, 770, 1026, 1282, 1538}
	case "ws":
		p.Name = "CPS WS rustls/aws-lc compatibility (Go/uTLS)"
		p.CipherSuites = []uint16{4866, 4865, 4867, 49196, 49195, 52393, 49200, 49199, 52392, 255}
		p.Extensions = []uint16{0, 5, 10, 11, 13, 23, 35, 43, 45, 51}
		p.Curves = []uint16{4588, 29, 23, 24}
		p.SignatureAlgorithms = []uint16{1283, 1027, 1539, 2055, 2054, 2053, 2052, 1537, 1281, 1025, 2308, 2309, 2310}
	default:
		return nil
	}
	return p
}
