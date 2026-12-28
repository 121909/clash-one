package warp

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	APIBase           = "https://api.cloudflareclient.com/v0a4471"
	DefaultH3Host     = "162.159.198.1"
	DefaultH3Port     = 4443
	DefaultH2Host     = "162.159.198.3"
	DefaultH2Port     = 443
	DefaultH3Endpoint = DefaultH3Host + ":4443"
	DefaultH2Endpoint = DefaultH2Host + ":443"
	SNI               = "consumer-masque.cloudflareclient.com"
	APIBaseURL        = APIBase
	DefaultH3Server   = DefaultH3Host
	DefaultH2Server   = DefaultH2Host
	DefaultSNI        = SNI
)

type Identity struct {
	PrivateKey string
	PublicKey  string
	IP         string
	IPv6       string
}

type StatusError struct {
	Code   int
	Reason string
}

func (e *StatusError) Error() string { return e.Reason }

type registrationResponse struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Config struct {
		Peers []struct {
			PublicKey string `json:"public_key"`
		} `json:"peers"`
		Interface struct {
			Addresses struct {
				V4 string `json:"v4"`
				V6 string `json:"v6"`
			} `json:"addresses"`
		} `json:"interface"`
	} `json:"config"`
}

func RegisterWithClient(ctx context.Context, client *http.Client, baseURL, name string) (Identity, error) {
	if client == nil {
		client = http.DefaultClient
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = APIBase
	}
	curveKey := make([]byte, 32)
	if _, err := rand.Read(curveKey); err != nil {
		return Identity{}, fmt.Errorf("生成注册密钥失败")
	}
	curveKey[0] &= 248
	curveKey[31] &= 127
	curveKey[31] |= 64
	serial := make([]byte, 8)
	if _, err := rand.Read(serial); err != nil {
		return Identity{}, fmt.Errorf("生成设备序列号失败")
	}
	request := map[string]any{
		"key": base64.StdEncoding.EncodeToString(curveKey), "install_id": "", "fcm_token": "",
		"tos": time.Now().UTC().Format("2006-01-02T15:04:05.000-07:00"), "model": "PC",
		"serial_number": hex.EncodeToString(serial), "os_version": "", "key_type": "curve25519",
		"tunnel_type": "wireguard", "locale": "en_US",
	}
	first, err := requestJSON(ctx, client, http.MethodPost, strings.TrimRight(baseURL, "/")+"/reg", "", request)
	if err != nil {
		return Identity{}, err
	}
	var reg registrationResponse
	if err := json.Unmarshal(first, &reg); err != nil || reg.ID == "" || reg.Token == "" {
		return Identity{}, errors.New("Cloudflare 注册响应缺少设备信息")
	}
	if len(reg.Config.Peers) == 0 || strings.TrimSpace(reg.Config.Peers[0].PublicKey) == "" || strings.TrimSpace(reg.Config.Interface.Addresses.V4) == "" || strings.TrimSpace(reg.Config.Interface.Addresses.V6) == "" {
		return Identity{}, errors.New("Cloudflare 注册响应缺少隧道配置")
	}
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Identity{}, fmt.Errorf("生成 MASQUE 密钥失败")
	}
	privateDER, err := x509.MarshalECPrivateKey(private)
	if err != nil {
		return Identity{}, fmt.Errorf("编码 MASQUE 私钥失败")
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		return Identity{}, fmt.Errorf("编码 MASQUE 公钥失败")
	}
	patch := map[string]any{
		"key": base64.StdEncoding.EncodeToString(publicDER), "key_type": "secp256r1",
		"tunnel_type": "masque", "name": strings.TrimSpace(name),
	}
	second, err := requestJSON(ctx, client, http.MethodPatch, strings.TrimRight(baseURL, "/")+"/reg/"+url.PathEscape(reg.ID), reg.Token, patch)
	if err != nil {
		return Identity{}, err
	}
	var updated registrationResponse
	if err := json.Unmarshal(second, &updated); err != nil {
		return Identity{}, errors.New("Cloudflare MASQUE 响应格式无效")
	}
	if len(updated.Config.Peers) == 0 || strings.TrimSpace(updated.Config.Peers[0].PublicKey) == "" {
		return Identity{}, errors.New("Cloudflare MASQUE 响应缺少端点公钥")
	}
	peer := strings.TrimSpace(updated.Config.Peers[0].PublicKey)
	peer = strings.ReplaceAll(peer, "-----BEGIN PUBLIC KEY-----", "")
	peer = strings.ReplaceAll(peer, "-----END PUBLIC KEY-----", "")
	peer = strings.Join(strings.Fields(peer), "")
	if _, err := base64.StdEncoding.DecodeString(peer); err != nil {
		return Identity{}, errors.New("Cloudflare MASQUE 端点公钥无效")
	}
	ip := strings.TrimSpace(strings.Split(updated.Config.Interface.Addresses.V4, "/")[0])
	ipv6 := strings.TrimSpace(strings.Split(updated.Config.Interface.Addresses.V6, "/")[0])
	if ip == "" || ipv6 == "" {
		return Identity{}, errors.New("Cloudflare MASQUE 响应缺少地址")
	}
	return Identity{PrivateKey: base64.StdEncoding.EncodeToString(privateDER), PublicKey: peer, IP: ip, IPv6: ipv6}, nil
}

func requestJSON(ctx context.Context, client *http.Client, method, endpoint, token string, body any) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("Cloudflare 注册请求编码失败")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("Cloudflare 注册请求创建失败")
	}
	req.Header.Set("User-Agent", "WARP for Android")
	req.Header.Set("CF-Client-Version", "a-6.35-4471")
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Cloudflare 注册请求失败")
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return nil, errors.New("Cloudflare 注册响应读取失败")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &StatusError{Code: resp.StatusCode, Reason: "Cloudflare 注册被限流 (429)，请稍后重试"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Cloudflare 注册请求失败 (HTTP %d)", resp.StatusCode)
	}
	return data, nil
}
