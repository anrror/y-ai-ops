package datasource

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
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// kubeconfigFile 是 kubeconfig 的 YAML 结构（只读取所需字段）。
type kubeconfigFile struct {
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

// kubeconfigData 是解析 kubeconfig 后的连接要素（server/namespace + base64 凭据）。
type kubeconfigData struct {
	server     string
	namespace  string
	clientCert string // base64 client-certificate-data
	clientKey  string // base64 client-key-data
	ca         string // base64 certificate-authority-data（可空）
}

// K8sClient 是 kube-apiserver 的 mTLS 客户端：解析 kubeconfig，提取 server/
// client cert/key；CA 数据可用则直接作信任锚，否则先做一次带 client cert 的
// InsecureSkipVerify 握手提取服务器证书链作信任锚（CA 自愈），再标准 mTLS。
type K8sClient struct {
	baseURL   string
	namespace string
	http      *http.Client
}

// NewK8sClient 解析 kubeconfigPath，构建 mTLS 客户端（CA 可用则用之，否则握手自愈）。
func NewK8sClient(kubeconfigPath string) (*K8sClient, error) {
	kc, err := readKubeconfig(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	if kc.clientCert == "" || kc.clientKey == "" {
		return nil, fmt.Errorf("datasource: kubeconfig missing client certificate/key")
	}

	certData, err := base64.StdEncoding.DecodeString(kc.clientCert)
	if err != nil {
		return nil, fmt.Errorf("datasource: decode client cert: %w", err)
	}
	keyData, err := base64.StdEncoding.DecodeString(kc.clientKey)
	if err != nil {
		return nil, fmt.Errorf("datasource: decode client key: %w", err)
	}
	cert, err := tls.X509KeyPair(certData, keyData)
	if err != nil {
		return nil, fmt.Errorf("datasource: client cert+key pair: %w", err)
	}

	pool, err := resolveTrustPool(kc)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:      pool,
				Certificates: []tls.Certificate{cert},
			},
		},
		Timeout: 15 * time.Second,
	}
	return &K8sClient{baseURL: kc.server, namespace: kc.namespace, http: client}, nil
}

// NewK8sClientWithHTTPClient 解析 kubeconfig 的 server + namespace，但使用
// 调用方注入的 *http.Client（供测试注入 fake apiserver，跳过真实 mTLS）。
func NewK8sClientWithHTTPClient(kubeconfigPath string, c *http.Client) (*K8sClient, error) {
	kc, err := readKubeconfig(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	return &K8sClient{baseURL: kc.server, namespace: kc.namespace, http: c}, nil
}

// readKubeconfig 读取并解析 kubeconfig，提取 server/namespace 与 base64 凭据。
func readKubeconfig(path string) (*kubeconfigData, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("datasource: read kubeconfig: %w", err)
	}
	var kc kubeconfigFile
	if err := yaml.Unmarshal(raw, &kc); err != nil {
		return nil, fmt.Errorf("datasource: parse kubeconfig: %w", err)
	}
	if len(kc.Clusters) == 0 {
		return nil, fmt.Errorf("datasource: kubeconfig has no clusters")
	}

	d := &kubeconfigData{
		server:    strings.TrimRight(kc.Clusters[0].Cluster.Server, "/"),
		namespace: "default",
		ca:        kc.Clusters[0].Cluster.CertificateAuthorityData,
	}
	for _, c := range kc.Contexts {
		if c.Name == kc.CurrentContext && c.Context.Namespace != "" {
			d.namespace = c.Context.Namespace
			break
		}
	}
	if len(kc.Users) > 0 {
		d.clientCert = kc.Users[0].User.ClientCertificateData
		d.clientKey = kc.Users[0].User.ClientKeyData
	}
	return d, nil
}

// resolveTrustPool 返回信任锚：CA 数据可用则直接解析；CA 缺失或损坏时
// 握手自愈（带 client cert 做 InsecureSkipVerify 握手提取服务器证书链）。
func resolveTrustPool(kc *kubeconfigData) (*x509.CertPool, error) {
	if kc.ca != "" {
		if caData, err := base64.StdEncoding.DecodeString(kc.ca); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(caData) {
				return pool, nil
			}
			// CA 损坏（如粘贴时字符丢失导致 DER 无效）：继续走握手自愈。
		}
	}

	certData, err := base64.StdEncoding.DecodeString(kc.clientCert)
	if err != nil {
		return nil, fmt.Errorf("datasource: decode client cert: %w", err)
	}
	keyData, err := base64.StdEncoding.DecodeString(kc.clientKey)
	if err != nil {
		return nil, fmt.Errorf("datasource: decode client key: %w", err)
	}
	cert, err := tls.X509KeyPair(certData, keyData)
	if err != nil {
		return nil, fmt.Errorf("datasource: client cert+key pair: %w", err)
	}

	probeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	serverCerts, err := probeServerCerts(probeCtx, strings.TrimPrefix(kc.server, "https://"), cert)
	if err != nil {
		return nil, fmt.Errorf("datasource: probe server certs: %w", err)
	}
	pool := x509.NewCertPool()
	for _, sc := range serverCerts {
		pool.AddCert(sc)
	}
	return pool, nil
}

// probeServerCerts 用 client cert 做一次 TLS 握手（跳过服务器证书验证），
// 返回服务器证书链，用于 CA 自愈（复用 cmd/connect 的思路）。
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

// getJSON 发起只读 GET 请求，把 200 响应体解码进 out（out 为 nil 时丢弃响应体）。
func (c *K8sClient) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("datasource: k8s GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("datasource: k8s GET %s: status %d %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("datasource: k8s decode %s: %w", path, err)
	}
	return nil
}

// k8sSource 是基于 K8sClient 的 Kubernetes 只读数据源。
type k8sSource struct {
	name string
	c    *K8sClient
}

// NewK8sSource 构造 Kubernetes 数据源（接受已建立的 *K8sClient）。
func NewK8sSource(name string, c *K8sClient) Source {
	return &k8sSource{name: name, c: c}
}

func (s *k8sSource) Name() string { return s.name }
func (s *k8sSource) Type() Type   { return TypeK8s }

// Ping 用 GET /version 探测连通性。
func (s *k8sSource) Ping(ctx context.Context) error {
	return s.c.getJSON(ctx, "/version", nil)
}

// Describe 枚举 namespaces 并取版本，映射为
// {"git_version": "...", "namespaces": [...], "namespace_count": N}。
func (s *k8sSource) Describe(ctx context.Context) (map[string]any, error) {
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if err := s.c.getJSON(ctx, "/version", &version); err != nil {
		return nil, err
	}

	var nsList struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := s.c.getJSON(ctx, "/api/v1/namespaces", &nsList); err != nil {
		return nil, err
	}

	namespaces := make([]string, 0, len(nsList.Items))
	for _, it := range nsList.Items {
		namespaces = append(namespaces, it.Metadata.Name)
	}

	return map[string]any{
		"git_version":     version.GitVersion,
		"namespaces":      namespaces,
		"namespace_count": len(namespaces),
	}, nil
}
