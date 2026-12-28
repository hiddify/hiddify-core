package hcore

/*
#include "stdint.h"
*/

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"

	"net"
	_ "net/http/pprof"
	"os"
	"path/filepath"
	"strconv"
	sync "sync"
	"time"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/db"
	"github.com/hiddify/hiddify-core/v2/ezytel"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hello"
	hutils "github.com/hiddify/hiddify-core/v2/hutils"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/log"
	E "github.com/sagernet/sing/common/exceptions"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	_ "google.golang.org/grpc/encoding/gzip"
)

// MaxMessageSize is the largest request a server of the core takes: a start of the VPN service carries the
// profile and the local files it names, up to 32 MB of them (adminbgservice.writeResources). gRPC's own
// limit is 4 MB.
const MaxMessageSize = 64 << 20

type CoreService struct {
	UnimplementedCoreServer
}

// goroutineSnapshotsOnce starts the snapshot loop once per process. Setup runs again after
// CloseGrpcServer (Android sets the core up on every connect): each run started another loop
// that never ended, and moved this process's own snapshot aside as the previous run's.
var goroutineSnapshotsOnce sync.Once

// deviceKeyFile holds this device's private key, under the base path: beside the app's gRPC identity,
// in the private storage of the app, in a folder its Android backups leave out.
const deviceKeyFile = "grpc/device.key"

// Setup sets the core up; a panic in it is returned as the error, so a caller does not take the
// core for set up.
func Setup(params *SetupRequest, platformInterface libbox.PlatformInterface) (err error) {
	defer config.DeferPanicToError("setup", func(recovered error) {
		Log(LogLevel_FATAL, LogType_CORE, recovered.Error())
		err = recovered
	})
	if params.Debug {
		go func() {
			http.ListenAndServe("localhost:6060", nil)
		}()
	}
	mu.Lock()
	defer mu.Unlock()
	if server := grpcServer[params.Mode]; server != nil {
		if listensOn(grpcAddress[params.Mode], params.Listen) {
			Log(LogLevel_WARNING, LogType_CORE, "grpcServer already started")
			return nil
		}
		// The app moved this core to another port (its usual one is taken, hiddify-app#2625): the
		// core outlived the app's Dart side (a hot restart, or an Android activity made again), and
		// left where it was, the app would ask a port nothing listens on.
		Log(LogLevel_WARNING, LogType_CORE, "grpcServer moves from ", grpcAddress[params.Mode], " to ", params.Listen)
		server.Stop()
		delete(grpcServer, params.Mode)
		delete(grpcAddress, params.Mode)
		_, err := StartGrpcServerByMode(params.Listen, params.Mode)
		return err
	}
	static.BaseContext = libbox.BaseContext(platformInterface)
	static.setupDebug = params.Debug
	static.debug.Store(params.Debug)
	static.globalPlatformInterface = platformInterface
	tcpConn := true // runtime.GOOS == "windows" // TODO add TVOS
	libbox.Setup(
		libbox.SetupOptions{
			BasePath:    params.BasePath,
			WorkingPath: params.WorkingDir,
			TempPath:    params.TempDir,
			// IsTVOS:          !tcpConn,
			FixAndroidStack: params.FixAndroidStack,
			LogMaxLines:     100,
			Debug:           params.Debug,
			OomMemoryLimit:  deviceMemoryLimit,
			// iOS: the OOM killer of the network extension, as sing-box for Apple (oom.go)
			OomKillerEnabled:    oomKillerEnabled(),
			AppVersion:          appVersion,
			AppMarketingVersion: appMarketingVersion,
		})

	hutils.RedirectStderr(fmt.Sprint(params.WorkingDir, "/data/stderr", params.Mode, ".log"))

	Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("libbox.Setup success %s %s %s %v", params.BasePath, params.WorkingDir, params.TempDir, tcpConn))
	if deviceMemoryLimit > 0 || deviceLowMemory {
		Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("device memory limit %d MB, low memory %v", deviceMemoryLimit>>20, deviceLowMemory))
	}

	sWorkingPath = params.WorkingDir
	sSetupMode = params.Mode
	confenc.SetDeviceKeyFile(filepath.Join(params.BasePath, deviceKeyFile))
	cleanupLeftovers()
	if !runRecordsOff {
		goroutineSnapshotsOnce.Do(func() {
			keepPreviousGoroutineSnapshot(sWorkingPath, sSetupMode)
			go writeGoroutineSnapshots(static.BaseContext, sWorkingPath, sSetupMode)
		})
	}
	// a check still running would write its result into the database of the new working directory
	config.StopTLSEngineCheck()
	os.Chdir(sWorkingPath)
	sTempPath = params.TempDir
	sUserID = os.Getuid()
	sGroupID = os.Getgid()

	var defaultWriter io.Writer
	if !params.Debug {
		defaultWriter = io.Discard
	}
	factory, err := log.New(
		log.Options{
			DefaultWriter: defaultWriter,
			BaseTime:      time.Now(),
			Observable:    true,
			// Options: option.LogOptions{
			// 	Disabled: false,
			// 	Level:    "trace",
			// 	Output:   "stdout",
			// },
		})
	static.CoreLogFactory = factory

	if err != nil {
		return E.Cause(err, "create logger")
	}
	if !runRecordsOff {
		startHeartbeat(sWorkingPath) // first: it reads the previous run's draft, which the recorder takes away
	}
	startOOMRecorder()

	Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("StartGrpcServerByMode %s %d\n", params.Listen, params.Mode))
	switch params.Mode {
	case SetupMode_OLD:
		statusPropagationPort = int64(params.FlutterStatusPort)
	// case SetupMode_GRPC_BACKGROUND_INSECURE:
	default:
		_, err := StartGrpcServerByMode(params.Listen, params.Mode)
		if err != nil {
			return err
		}
		if isMutualTLS(params.Mode) {
			// the app made its client identity before setting the core up
			if err := trustStoredClientCertificate(params.BasePath); err != nil {
				Log(LogLevel_WARNING, LogType_CORE, "no stored client certificate to trust: ", err.Error())
			}
		}
	}
	settings := db.GetTable[hcommon.AppSettings]()
	val, err := settings.Get("HiddifySettingsJson")
	Log(LogLevel_DEBUG, LogType_CORE, "HiddifySettingsJson", val, err)
	if val == nil || err != nil {
		// if params.Mode == SetupMode_GRPC_BACKGROUND_INSECURE {
		_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: ""}, false)
		if err != nil {
			Log(LogLevel_ERROR, LogType_CORE, E.Cause(err, "ChangeHiddifySettings").Error())
		}
	} else {
		// settings := db.GetTable[hcommon.AppSettings]()
		if err := restoreHiddifySettings(val.Value.(string)); err != nil {
			Log(LogLevel_ERROR, LogType_CORE, E.Cause(err, "read the kept settings").Error())
		}

	}
	return InitHiddifyService()
}

func StartGrpcServer(listenAddressG string, service string) (*grpc.Server, error) {
	lis, err := net.Listen("tcp", listenAddressG)
	if err != nil {
		log.Error("failed to listen: %v", err)
		return nil, err
	}
	s := grpc.NewServer()
	if service == "core" {
		// Setup("./tmp/", "./tmp", "./tmp", 11111, false)
		RegisterCoreServer(s, &CoreService{})
		// pb.RegisterExtensionHostServiceServer(s, &extension.ExtensionHostService{})
	} else if service == "hello" {
		// RegisterHelloServer(s, &hello.HelloService{})
	} else if service == "ezytel" {
		ezytel.RegisterEzytelServer(s, ezytel.NewEzytelService(""))
	} else if service == "tunnel" {
		// RegisterTunnelServiceServer(s, &TunnelService{})
	}
	log.Info("Server listening on %s", listenAddressG)
	go func() {
		if err := s.Serve(lis); err != nil {
			log.Error("failed to serve: %v", err)
		}
		log.Info("Server stopped")
		// cancel()
	}()
	return s, nil
}

func StartCoreGrpcServer(listenAddressG string) (*grpc.Server, error) {
	return StartGrpcServer(listenAddressG, "core")
}

func StartHelloGrpcServer(listenAddressG string) (*grpc.Server, error) {
	return StartGrpcServer(listenAddressG, "hello")
}

var (
	certpair   *hutils.CertificatePair
	grpcServer map[SetupMode]*grpc.Server = make(map[SetupMode]*grpc.Server)
	// the address each server of grpcServer listens on
	grpcAddress = make(map[SetupMode]string)
	caCertPool  = x509.NewCertPool()
	mu          = sync.Mutex{}

	// listenTCP is net.Listen; a test gives a listener it can make fail
	listenTCP = net.Listen
)

// StartGrpcServerByMode starts a gRPC server on the specified address with mTLS.
func StartGrpcServerByMode(listenAddressG string, mode SetupMode) (*grpc.Server, error) {
	// host:port, [::1]:port too. Port 0 lets the system choose a free one: GrpcListenAddress tells
	// which (several cores on one machine, hiddify-app#2625).
	_, portStr, err := net.SplitHostPort(listenAddressG)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %s: %v", listenAddressG, err)
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("failed to convert port %s to uint16: %v", portStr, err)
	}
	if port != 0 && hutils.IsPortInUse(uint16(port)) {
		return nil, fmt.Errorf("port %s is already in use", portStr)
	}
	// Fetch the server private key and public key from the database
	if _, exists := grpcServer[mode]; exists {
		Log(LogLevel_WARNING, LogType_CORE, "grpcServer already started")
		return grpcServer[mode], nil
	}

	// the server is stored only once it listens: a server stored before a failed listen made
	// every later Setup answer "already started" with nothing listening
	var server *grpc.Server
	if mode == SetupMode_GRPC_BACKGROUND_INSECURE || mode == SetupMode_GRPC_NORMAL_INSECURE {
		server = grpc.NewServer(grpc.MaxRecvMsgSize(MaxMessageSize))
	} else {
		if err := loadServerCertificate(); err != nil {
			return nil, err
		}
		// Load server certificate and private key
		serverCert, err := tls.X509KeyPair(certpair.Certificate, certpair.PrivateKey)
		if err != nil {
			Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("failed to load server certificate and key: %v\n", err))

			return nil, err
		}

		// Create TLS credentials for the gRPC server
		tlsConfig := &tls.Config{
			Certificates: []tls.Certificate{serverCert},
			ClientAuth:   tls.RequireAndVerifyClientCert, // Enforce mutual TLS (mTLS)
			ClientCAs:    caCertPool,                     // Client CAs to verify client certificates
			MinVersion:   tls.VersionTLS12,
		}

		// Create a new gRPC server with TLS credentials
		creds := credentials.NewTLS(tlsConfig)
		server = grpc.NewServer(grpc.Creds(creds), grpc.MaxRecvMsgSize(MaxMessageSize))
	}
	// Register your gRPC service here
	RegisterCoreServer(server, &CoreService{})
	hello.RegisterHelloServer(server, &hello.HelloService{})
	ezytel.RegisterEzytelServer(server, ezytel.NewEzytelService(""))
	// Listen on the provided address
	lis, err := listenTCP("tcp", listenAddressG)
	if err != nil {
		Log(LogLevel_ERROR, LogType_CORE, fmt.Sprintf("failed to listen on %s: %v\n", listenAddressG, err))
		return nil, err
	}
	grpcServer[mode] = server
	grpcAddress[mode] = lis.Addr().String()
	Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("grpcServer started on %s\n", lis.Addr()))
	log.Info("Server listening on ", lis.Addr())

	// Run the server in a goroutine
	go func() {
		defer config.DeferPanicToError("grpcsetup", func(err error) {
			Log(LogLevel_FATAL, LogType_CORE, err.Error())
			<-time.After(5 * time.Second)
		})
		if err := server.Serve(lis); err != nil { // not grpcServer[mode]: CloseGrpcServer deletes it
			Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("failed to serve: %v\n", err))
		}
		Log(LogLevel_DEBUG, LogType_CORE, "Server stopped")
		// A server that stopped serving by itself (its listener failed) is forgotten, so the next
		// Setup starts one: kept, Setup answered "already started" with nothing listening, and the
		// app's calls were refused until it was closed. One CloseGrpcServer stopped is already
		// deleted, or replaced by a new one.
		mu.Lock()
		defer mu.Unlock()
		if grpcServer[mode] == server {
			delete(grpcServer, mode)
			delete(grpcAddress, mode)
			server.Stop()
		}
	}()

	return server, nil
}

// loadServerCertificate sets certpair, the certificate every mTLS server of this process presents.
//
// It is loaded once per process. On Android the app's core and the VPN service's core run in the
// same process, and the app pins the certificate it fetched when it set its core up. Reading it
// again for the second server could fail (the store busy or not written yet on a first run), and
// the new certificate made then replaced the pinned one: the app's call to the VPN service's core
// failed with "self signed certificate" (hiddify-app#2473).
func loadServerCertificate() error {
	if certpair != nil {
		return nil
	}
	table := db.GetTable[hcommon.AppSettings]()
	// a new certificate replaces the stored one, which a client of another process (the iOS
	// app, for its extension's core) has pinned: it is made only when there is no usable one,
	// never because the store could not be read
	grpcServerPrivateKey, err := table.Get("grpc_server_private_key")
	if err != nil && !absentOrInvalid(err) {
		return E.Cause(err, "read the gRPC server certificate")
	}
	grpcServerPublicKey, err2 := table.Get("grpc_server_public_key")
	if err2 != nil && !absentOrInvalid(err2) {
		return E.Cause(err2, "read the gRPC server certificate")
	}
	if err == nil && err2 == nil {
		pub, ok1 := grpcServerPublicKey.Value.([]byte)
		priv, ok2 := grpcServerPrivateKey.Value.([]byte)
		if ok1 && ok2 && hutils.CertificateHasLoopbackSAN(pub) {
			certpair = &hutils.CertificatePair{Certificate: pub, PrivateKey: priv}
			return nil
		}
	}
	Log(LogLevel_DEBUG, LogType_CORE, fmt.Sprintf("generating new grpc server certificate (load err: %v %v)\n", err, err2))
	pair, err := hutils.GenerateCertificatePair()
	if err != nil {
		Log(LogLevel_ERROR, LogType_CORE, fmt.Sprintf("failed to generate certificate pair: %v", err))
		return err
	}
	certpair = pair
	if err := table.UpdateInsert(
		&hcommon.AppSettings{Id: "grpc_server_public_key", Value: pair.Certificate},
		&hcommon.AppSettings{Id: "grpc_server_private_key", Value: pair.PrivateKey},
	); err != nil {
		// this process keeps using it; another process (the iOS extension) reads it from the store
		Log(LogLevel_WARNING, LogType_CORE, fmt.Sprintf("failed to store grpc server certificate: %v", err))
	}
	return nil
}

// absentOrInvalid reports whether a store error says the item is not there or not readable, as
// opposed to the store itself failing.
func absentOrInvalid(err error) bool {
	return errors.Is(err, db.ErrNotFound) || errors.Is(err, db.ErrInvalidValue)
}

// GetGrpcServerPublicKey returns the gRPC server's certificate (PEM).
//
// Under mu, which Setup holds while it sets certpair: Android asks for it from other threads (the
// app, the notification) while the service sets its core up, and read without the lock it raced
// that write. A caller during a setup gets the certificate the setup makes.
func GetGrpcServerPublicKey() []byte {
	mu.Lock()
	defer mu.Unlock()
	if certpair == nil {
		return nil
	}
	return certpair.Certificate
}

// AddGrpcClientPublicKey trusts a client certificate (PEM CERTIFICATE) for mTLS.
// A bare PUBLIC KEY is rejected — TLS client auth requires the full certificate the
// client will present, which must be added to ClientCAs.
// StoredClientCertificateFile is where the app keeps the client certificate it presents to this
// server, relative to the base path. The core reads it itself when it is set up, so the platform
// code never has to pass the certificate.
const StoredClientCertificateFile = "grpc/client.crt"

func parseClientCertificate(clientPublicKey []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(clientPublicKey)
	if block == nil {
		return nil, fmt.Errorf("failed to decode client PEM")
	}
	switch block.Type {
	case "CERTIFICATE":
		parsed, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse client certificate: %v", err)
		}
		return parsed, nil
	case "PUBLIC KEY":
		return nil, fmt.Errorf("client CERTIFICATE PEM required for mTLS, got PUBLIC KEY")
	default:
		return nil, fmt.Errorf("unsupported PEM type %q (want CERTIFICATE)", block.Type)
	}
}

func AddGrpcClientPublicKey(clientPublicKey []byte) error {
	cert, err := parseClientCertificate(clientPublicKey)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	caCertPool.AddCert(cert)
	return nil
}

// trustStoredClientCertificate makes the server accept the client certificate stored under
// basePath; mu must be held.
func trustStoredClientCertificate(basePath string) error {
	pemBytes, err := os.ReadFile(filepath.Join(basePath, StoredClientCertificateFile))
	if err != nil {
		return err
	}
	cert, err := parseClientCertificate(pemBytes)
	if err != nil {
		return err
	}
	caCertPool.AddCert(cert)
	return nil
}

// isMutualTLS reports whether clients of the mode must present a certificate.
func isMutualTLS(mode SetupMode) bool {
	return mode == SetupMode_GRPC_NORMAL || mode == SetupMode_GRPC_BACKGROUND
}

func CloseGrpcServer(mode SetupMode) {
	mu.Lock()
	defer mu.Unlock()
	if server, ok := grpcServer[mode]; ok && server != nil {
		server.Stop()
		delete(grpcServer, mode)
		delete(grpcAddress, mode)
	}
}

// GrpcListenAddress is the address the gRPC server of the mode listens on, with the port the
// system chose when it was asked for port 0; empty while that server does not run.
func GrpcListenAddress(mode SetupMode) string {
	mu.Lock()
	defer mu.Unlock()
	return grpcAddress[mode]
}

// listensOn reports whether a server bound to address serves a Setup that asks for listen: the
// same address, any port when listen asks for port 0, or any address when it asks for none.
func listensOn(address, listen string) bool {
	if address == listen || listen == "" {
		return true
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil || port != "0" {
		return false
	}
	boundHost, _, err := net.SplitHostPort(address)
	return err == nil && boundHost == host
}
