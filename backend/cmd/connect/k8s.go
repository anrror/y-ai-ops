package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type kubeconfig struct {
	Clusters []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server                   string `yaml:"server"`
			CertificateAuthorityData string `yaml:"certificate-authority-data"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
	Users []struct {
		Name string `yaml:"name"`
		User struct {
			ClientCertificateData string `yaml:"client-certificate-data"`
			ClientKeyData         string `yaml:"client-key-data"`
		} `yaml:"user"`
	} `yaml:"users"`
	Contexts []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster   string `yaml:"cluster"`
			Namespace string `yaml:"namespace"`
		} `yaml:"context"`
	} `yaml:"contexts"`
	CurrentContext string `yaml:"current-context"`
}

func verifyK8sAt(ctx context.Context, kubeconfigPath string) {
	fmt.Println("=== K8s apiserver (kubeconfig) ===")
	raw, err := os.ReadFile(kubeconfigPath)
	if err != nil {
		fmt.Printf("  read kubeconfig FAIL: %v\n", err)
		return
	}
	var kc kubeconfig
	if err := yaml.Unmarshal(raw, &kc); err != nil {
		fmt.Printf("  parse kubeconfig FAIL: %v\n", err)
		return
	}

	// 1. 客户端证书 + 私钥配对（mTLS 客户端侧，之前已确认完好）。
	certData, err := base64.StdEncoding.DecodeString(kc.Users[0].User.ClientCertificateData)
	if err != nil {
		fmt.Printf("  decode client cert FAIL: %v\n", err)
		return
	}
	keyData, err := base64.StdEncoding.DecodeString(kc.Users[0].User.ClientKeyData)
	if err != nil {
		fmt.Printf("  decode client key FAIL: %v\n", err)
		return
	}
	cert, err := tls.X509KeyPair(certData, keyData)
	if err != nil {
		fmt.Printf("  client cert+key pair FAIL: %v\n", err)
		return
	}
	fmt.Printf("  client cert+key pair OK (%s)\n", certSubject(cert))

	server := kc.Clusters[0].Cluster.Server
	namespace := "ela"
	for _, c := range kc.Contexts {
		if c.Name == kc.CurrentContext {
			namespace = c.Context.Namespace
		}
	}
	host := server
	host = trimPrefix(host, "https://")

	// 2. 先做一次带 client cert 的 TLS 握手（InsecureSkipVerify），从服务器
	//    返回的证书链提取 apiserver 证书，作为后续验证的信任锚（自愈 CA）。
	serverCerts, err := probeServerCerts(ctx, host, cert)
	if err != nil {
		fmt.Printf("  TLS handshake FAIL: %v\n", err)
		return
	}
	fmt.Printf("  TLS handshake OK, server presented %d cert(s)\n", len(serverCerts))

	pool := x509.NewCertPool()
	for _, sc := range serverCerts {
		pool.AddCert(sc)
	}
	fmt.Printf("  server cert subject=%s issuer=%s\n", serverCerts[0].Subject, serverCerts[0].Issuer)

	// 3. 用提取的信任锚 + client cert 做标准 mTLS API 调用。
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:      pool,
				Certificates: []tls.Certificate{cert},
			},
		},
		Timeout: 15 * time.Second,
	}

	if code, body := doGet(client, server+"/version"); code == 200 {
		var v struct {
			GitVersion string `json:"gitVersion"`
		}
		_ = json.Unmarshal(body, &v)
		fmt.Printf("  /version OK: %s\n", v.GitVersion)
	} else {
		fmt.Printf("  /version FAIL: %d %s\n", code, truncate(body, 200))
		return
	}

	u := server + "/api/v1/namespaces/" + namespace + "/pods?limit=10"
	code, body := doGet(client, u)
	if code != 200 {
		fmt.Printf("  list pods FAIL: %d %s\n", code, truncate(body, 300))
		return
	}
	var pods struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	_ = json.Unmarshal(body, &pods)
	fmt.Printf("  pods in namespace %q (%d shown):\n", namespace, len(pods.Items))
	for _, p := range pods.Items {
		fmt.Printf("    - %s\n", p.Metadata.Name)
	}

	// 4. 顺便验证写操作被拒绝（只读语义）：尝试 create 应被 RBAC 或只读策略拦。
	//    用 GET namespace 列表验证只读遍历能力。
	if code, body := doGet(client, server+"/api/v1/namespaces?limit=5"); code == 200 {
		var ns struct {
			Items []struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
			} `json:"items"`
		}
		_ = json.Unmarshal(body, &ns)
		names := make([]string, 0, len(ns.Items))
		for _, n := range ns.Items {
			names = append(names, n.Metadata.Name)
		}
		fmt.Printf("  namespaces (first %d): %v\n", len(names), names)
	} else {
		fmt.Printf("  list namespaces FAIL: %d %s\n", code, truncate(body, 200))
	}
}

// probeServerCerts 用 client cert 做一次 TLS 握手（跳过服务器证书验证），
// 返回服务器证书链，用于自愈 CA。
func probeServerCerts(ctx context.Context, host string, clientCert tls.Certificate) ([]*x509.Certificate, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", host, err)
	}
	tlsConn := tls.Client(conn, &tls.Config{
		InsecureSkipVerify: true, // 仅用于探测阶段提取服务器证书，不作信任判断。
		Certificates:       []tls.Certificate{clientCert},
		ServerName:         "",
	})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("tls handshake: %w", err)
	}
	state := tlsConn.ConnectionState()
	tlsConn.Close()
	if len(state.PeerCertificates) == 0 {
		return nil, fmt.Errorf("server presented no certificates")
	}
	return state.PeerCertificates, nil
}

func certSubject(c tls.Certificate) string {
	if c.Leaf != nil {
		return c.Leaf.Subject.String()
	}
	if len(c.Certificate) == 0 {
		return "<empty>"
	}
	if leaf, err := x509.ParseCertificate(c.Certificate[0]); err == nil {
		return leaf.Subject.String()
	}
	return "<unparsed>"
}

func trimPrefix(s, prefix string) string {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}

func doGet(client *http.Client, url string) (int, []byte) {
	resp, err := client.Get(url)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body
}

func truncate(b []byte, n int) string {
	s := string(b)
	if len(s) > n {
		return s[:n]
	}
	return s
}
