package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"time"

	"openiter/internal/handler"
	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/internal/store"
	"openiter/pkg/util"
)

// Run 完成依赖装配、恢复未完成的运行并启动 HTTP 服务。
func Run() {
	addr := util.Env("OPENITER_ADDR", "127.0.0.1:8086")
	users := map[string]model.User{}
	if raw := os.Getenv("OPENITER_USERS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &users); err != nil {
			log.Fatal("OPENITER_USERS 格式无效")
		}
	}
	for name, user := range users {
		if user.Password == "" {
			log.Fatalf("用户 %s 缺少有效密码", name)
		}
		// 类型化账号（平台管理者/企业管理员/企业成员/C 端）可以不填岗位角色；
		// 历史账号仍要求 Space + Role，避免升级后行为漂移。
		if user.Type != "" {
			if !slices.Contains(model.UserTypes, user.Type) {
				log.Fatalf("用户 %s 的用户类型无效：%s", name, user.Type)
			}
			if user.Space == "" {
				user.Space = user.OrgID
				if user.Space == "" {
					user.Space = "默认空间"
				}
			}
			if user.Role == "" {
				switch user.Type {
				case model.UserTypePlatformAdmin:
					user.Role = "admin"
				case model.UserTypeEnterpriseAdmin:
					user.Role = "lead"
				default:
					user.Role = "developer"
				}
			}
		} else {
			// 历史研发岗位角色自动映射为通用角色，避免升级后账号被拒。
			user.Role = model.NormalizeRole(user.Role)
			if user.Space == "" || user.Role == "" {
				log.Fatalf("用户 %s 缺少有效空间或角色", name)
			}
		}
		user.Name = name
		users[name] = user
	}
	demo := len(users) == 0
	if os.Getenv("OPENITER_SSO_REQUIRED") == "1" && (demo || len(os.Getenv("OPENITER_SSO_PROXY_SECRET")) < 32) {
		log.Fatal("SSO 强制模式需要正式账号及至少 32 字节的代理共享密钥")
	}
	if demo {
		host, _, _ := net.SplitHostPort(addr)
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			log.Fatal("演示模式仅支持环回地址，请配置 OPENITER_USERS")
		}
	}
	statePath := "data/state.json"
	if demo {
		statePath = "data/demo.json"
	}
	state, err := store.Open(util.Env("OPENITER_STATE", statePath))
	if err != nil {
		log.Fatal(err)
	}
	svc := service.New(state, users, demo, &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, context.Background())
	h := handler.New(svc)

	server := &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		Handler:           h.Routes(),
	}
	data, err := svc.Data()
	if err != nil {
		log.Fatal(err)
	}
	for id, run := range data.Runs {
		if run.Status == "running" {
			go svc.Advance(id)
		}
	}
	svc.StartCron()
	certFile := os.Getenv("OPENITER_TLS_CERT_FILE")
	keyFile := os.Getenv("OPENITER_TLS_KEY_FILE")
	deviceCA := os.Getenv("OPENITER_DEVICE_CA_FILE")
	if certFile != "" || keyFile != "" || deviceCA != "" {
		if certFile == "" || keyFile == "" {
			log.Fatal("TLS 需要 OPENITER_TLS_CERT_FILE 和 OPENITER_TLS_KEY_FILE")
		}
		server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		if deviceCA != "" {
			pem, err := os.ReadFile(deviceCA)
			pool := x509.NewCertPool()
			if err != nil || !pool.AppendCertsFromPEM(pem) {
				log.Fatal("无法加载 OPENITER_DEVICE_CA_FILE 中的设备 CA")
			}
			server.TLSConfig.ClientCAs = pool
			server.TLSConfig.ClientAuth = tls.VerifyClientCertIfGiven
		}
		log.Printf("OpenIter https://%s（演示模式=%t）", addr, demo)
		log.Fatal(server.ListenAndServeTLS(certFile, keyFile))
	}
	log.Printf("OpenIter http://%s（演示模式=%t）", addr, demo)
	log.Fatal(server.ListenAndServe())
}
