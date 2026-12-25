.ONESHELL:
PRODUCT_NAME=hiddify-core
BASENAME=$(PRODUCT_NAME)
BINDIR=bin
LIBNAME=$(PRODUCT_NAME)
CLINAME=HiddifyCli
# Windows' console launcher (cmd/launcher/main.c); HiddifyCli.exe in older cores
WIN_CLINAME=HiddifyCore

BRANCH=$(shell git branch --show-current)
VERSION=$(shell git describe --tags || echo "unknown version")
ifeq ($(OS),Windows_NT)
Not available for Windows! use bash in WSL
endif
CRONET_GO_VERSION := $(shell cat hiddify-sing-box/.github/CRONET_GO_VERSION)
# Build tags: single source of truth for every build, including CI (.github/workflows/build.yml
# reads them with `make -s print-<VAR>`). Only add platform-specific tags in the *_ADD_TAGS vars.
CORE_TAGS=with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api,with_grpc,with_awg,tfogo_checklinkname0,with_conntrack,grpcnotrace
PROTOCOL_TAGS=with_embedded_tor,with_openvpn,with_openconnect,with_masque,with_kcp,with_sudoku,with_shadowquic,with_bond,with_call,with_xdrive,with_ikev2,with_sstp
# Services in every build too. Left out on purpose: with_acme, with_cloudflared, with_tailcat,
# with_usbip, with_ccm and with_ocm.
# grpcnotrace: gRPC without golang.org/x/net/trace, whose HTML templates keep unused code in the core.
# Tailscale: a profile's tailscale endpoint joins the tailnet inside the one VPN (Android has a
# single VPN slot, hiddify-app#2839). The ts_omit_* tags drop what a client never uses, as
# upstream's libbox build does, to keep the size and memory down.
# On iOS 15 its tables take 1.7 MB of the 50 the VPN has, used or not. From iOS 16 on the system loads
# such tables only when they are read and does not count them, so it stays in the iOS build.
TAILSCALE_TAGS=with_tailscale,ts_omit_logtail,ts_omit_ssh,ts_omit_drive,ts_omit_taildrop,ts_omit_webclient,ts_omit_doctor,ts_omit_capture,ts_omit_kube,ts_omit_aws,ts_omit_synology,ts_omit_bird
SERVICE_TAGS=with_v2ray_api,$(TAILSCALE_TAGS)
# Naive (cronet) is part of every build unless disabled explicitly: `make NAIVE=0 <target>`
# (targets with no cronet library, e.g. CLI for mips/s390x and purego variants).
NAIVE ?= 1
ifeq ($(NAIVE),0)
NAIVE_TAGS=
else
NAIVE_TAGS=with_naive_outbound
endif
# tags(list...): joins tag lists with commas, skipping the empty ones.
empty :=
space := $(empty) $(empty)
comma := ,
tags = $(subst $(space),$(comma),$(strip $(1)))
COMMON_TAGS=$(call tags,$(CORE_TAGS) $(PROTOCOL_TAGS) $(SERVICE_TAGS))
TAGS=$(call tags,$(COMMON_TAGS) $(NAIVE_TAGS))
# Standalone CLI binary (build-binary job).
CLI_ADD_TAGS=with_dhcp
CLI_TAGS=$(call tags,$(COMMON_TAGS) $(CLI_ADD_TAGS) $(NAIVE_TAGS))
# OpenWrt SDK source build (platform/wrt/Makefile, whose GO_PKG_TAGS must match this): no naive (cronet
# is a native library) and the low-memory variant for routers.
WRT_TAGS=$(call tags,$(COMMON_TAGS) with_dhcp with_low_memory)
# No with_purego on Apple: it makes cronet dlopen a libcronet that iOS never ships ("cronet: library
# not found", hiddify-app#2475). Without it cronet-go links its static lib/ios_* and lib/tvos_* archives.
IOS_ADD_TAGS=with_dhcp,with_low_memory
MACOS_ADD_TAGS=with_dhcp
WINDOWS_ADD_TAGS=with_purego
# Optional build-time secrets (GitHub Actions; locally from a git-ignored .env of KEY=value lines):
# HIDDIFY_PRIVATE_KEY: the app's X25519 private key (base64url, hiddify-sing-box hiddify/secret). It
# opens configs encrypted for the app (v2/confenc) and the embedded Psiphon config; its public key is
# shown in the app. Unset, the build can encrypt configs but not run encrypted ones.
# PSIPHON_CONFIG (Psiphon config, JSON or base64) is embedded sealed for the app public key (config
# "hiddify"), only when the build has the private key to open it.
-include .env
EMBED_LDFLAGS=
ifneq ($(strip $(HIDDIFY_PRIVATE_KEY)),)
# embedded scrambled, so searching the binary for text does not give the key
PRIVATE_KEY_SCRAMBLED:=$(shell HIDDIFY_PRIVATE_KEY='$(strip $(HIDDIFY_PRIVATE_KEY))' go run ./cmd/internal/scramblekey)
ifeq ($(PRIVATE_KEY_SCRAMBLED),)
$(error failed to scramble HIDDIFY_PRIVATE_KEY)
endif
# GitHub hides the secret in its public logs, not this form of it, which make prints with the build
# command and anyone can undo: have it hidden too
ifneq ($(GITHUB_ACTIONS),)
$(info ::add-mask::$(PRIVATE_KEY_SCRAMBLED))
endif
EMBED_LDFLAGS+=-X github.com/sagernet/sing-box/hiddify/secret.privateKey=$(PRIVATE_KEY_SCRAMBLED)
ifneq ($(strip $(PSIPHON_CONFIG)),)
# passed on the command line: make 3.81 gives $(shell) no variable set in a makefile (.env)
PSIPHON_CONFIG_ENCRYPTED:=$(shell HIDDIFY_PRIVATE_KEY='$(strip $(HIDDIFY_PRIVATE_KEY))' PSIPHON_CONFIG='$(strip $(PSIPHON_CONFIG))' go run ./cmd/internal/encryptconfig)
ifeq ($(PSIPHON_CONFIG_ENCRYPTED),)
$(error failed to encrypt PSIPHON_CONFIG)
endif
EMBED_LDFLAGS+=-X github.com/sagernet/sing-box/protocol/psiphon.embeddedHiddifyConfig=$(PSIPHON_CONFIG_ENCRYPTED)
endif
endif
# DIAGNOSTICS_PUBLIC_KEY (GitHub Actions secret): the age public key (age1…) the sensitive part of
# every diagnostics report is encrypted to (v2/hcore/diagnostics_key.go); unset, reports are in the clear.
ifneq ($(strip $(DIAGNOSTICS_PUBLIC_KEY)),)
ifeq ($(filter age1%,$(strip $(DIAGNOSTICS_PUBLIC_KEY))),)
$(error DIAGNOSTICS_PUBLIC_KEY is not an age public key (age1…))
endif
EMBED_LDFLAGS+=-X github.com/hiddify/hiddify-core/v2/hcore.diagnosticsPublicKey=$(strip $(DIAGNOSTICS_PUBLIC_KEY))
endif
# Per-build UUID so the app can match its downloaded core to the tunnel service (Go only; Dart never embeds it).
ifeq ($(strip $(HIDDIFY_BUILD_ID)),)
HIDDIFY_BUILD_ID := $(shell (uuidgen 2>/dev/null || openssl rand -hex 16) | tr '[:upper:]' '[:lower:]' | tr -d '\n')
endif
EMBED_LDFLAGS+=-X github.com/hiddify/hiddify-core/v2/hcore/buildid.ID=$(strip $(HIDDIFY_BUILD_ID))
# the commit, 7 characters as git abbreviates it, for the diagnostics report (constants.Commit)
HIDDIFY_COMMIT ?= $(shell git rev-parse --short=7 HEAD 2>/dev/null)
EMBED_LDFLAGS+=-X github.com/hiddify/hiddify-core/v2/hcommon/constants.commit=$(strip $(HIDDIFY_COMMIT))
LDFLAGS=-w -s -checklinkname=0 -buildid= $${CODE_VERSION} $(EMBED_LDFLAGS)

# Small build (docs/small-core.md): the same features and protocols in a smaller library.
#   overlay   text/template without open-ended method lookup, so the linker drops unused methods
#   gcflags   code off the data path is not inlined; the packages that move or encrypt bytes are
#   pgo       the hot functions of a recorded proxy run are optimized (release/small/default.pgo),
#             but not in the standard library: its HTTP/2 server then copied a stack for every frame
# `make SMALL=0 <target>` builds without all three.
SMALL ?= 1
ifneq ($(SMALL),0)
SMALL_OVERLAY = $(shell GOOS= GOARCH= GOFLAGS= CGO_ENABLED=0 go run ./cmd/internal/smallstd $(abspath .build/smallstd))
SMALL_GOFLAGS = $(addprefix -overlay=,$(SMALL_OVERLAY)) -pgo=$(abspath release/small/default.pgo) \
	-gcflags=all=-l $(patsubst %,-gcflags=%=,$(shell sed -n "/^[a-z]/p" release/small/hot-packages.txt)) \
	-gcflags=std=-pgoprofile=
endif
# Android 6+ (the app needs 7) reads packed relocations: 14 MB of tables become 2.5 MB. The other
# flags let lld fold identical C++ functions of cronet and merge string tails.
ANDROID_LDFLAGS='-extldflags=-Wl,--pack-dyn-relocs=android,--icf=safe,--gc-sections,-O2'
GOBUILDLIB=CGO_ENABLED=1 go build $(SMALL_GOFLAGS) -trimpath -ldflags="$(LDFLAGS)" -buildmode=c-shared
GOBUILDSRV=CGO_ENABLED=1 go build $(SMALL_GOFLAGS) -ldflags="$(LDFLAGS)" -trimpath -tags $(TAGS)

# Windows PE files: keep the Go symbol table (no -s), drop only DWARF (-w).
# Symbol-less, fully stripped Go PE files are a classic feature of ML/heuristic AV
# verdicts (Webroot W32.Trojan.Gen, Bkav W32.Malware.*, DeepInstinct) on VirusTotal.
# The size cost is a few percent; the app logic is unchanged.
WINDOWS_LDFLAGS=-w -checklinkname=0 -buildid= $${CODE_VERSION} $(EMBED_LDFLAGS)
GOBUILDLIB_WINDOWS=CGO_ENABLED=1 go build $(SMALL_GOFLAGS) -trimpath -ldflags="$(WINDOWS_LDFLAGS)" -buildmode=c-shared
GOBUILDSRV_WINDOWS=CGO_ENABLED=1 go build $(SMALL_GOFLAGS) -ldflags="$(WINDOWS_LDFLAGS)" -trimpath -tags $(TAGS)

# go-winres embeds VERSIONINFO (CompanyName/ProductName/...), the icon and an
# application manifest into the Windows PE files. PE files without a version
# resource are another strong "unknown dropper" signal for AV engines.
GO_WINRES_VERSION=v0.3.3
# "v3.2.1-5-gabcdef" -> "3.2.1.5"; anything unparsable -> "0.0.0.0"
WIN_FILE_VERSION=$(shell printf '%s\n' "$(VERSION)" | sed -E 's/^v//; s/-([0-9]+)-g[0-9a-f]+.*$$/.\1/; s/[^0-9.].*$$//; s/\.+$$//' | awk -F. '{ printf "%d.%d.%d.%d", $$1, $$2, $$3, $$4 }')

CRONET_DIR=./cronet
.PHONY: protos
protos:
	go install github.com/pseudomuto/protoc-gen-doc/cmd/protoc-gen-doc@latest
	# protoc --go_out=./ --go-grpc_out=./ --proto_path=hiddifyrpc hiddifyrpc/*.proto
	# for f in $(shell find v2 -name "*.proto"); do \
	# 	protoc --go_opt=paths=source_relative --go-grpc_opt=paths=source_relative --go_out=./ --go-grpc_out=./  $$f; \
	# done
	# for f in $(shell find extension -name "*.proto"); do \
	# 	protoc --go_opt=paths=source_relative --go-grpc_opt=paths=source_relative --go_out=./ --go-grpc_out=./  $$f; \
	# done
	protoc --go_opt=paths=source_relative --go-grpc_opt=paths=source_relative --go_out=./ --go-grpc_out=./  $(shell find v2 -name "*.proto") $(shell find extension -name "*.proto")
	protoc --doc_out=./docs  --doc_opt=markdown,hiddifyrpc.md $(shell find v2 -name "*.proto") $(shell find extension -name "*.proto")
	# protoc --js_out=import_style=commonjs,binary:./extension/html/rpc/ --grpc-web_out=import_style=commonjs,mode=grpcwebtext:./extension/html/rpc/ $(shell find v2 -name "*.proto") $(shell find extension -name "*.proto")
	# npx browserify extension/html/rpc/extension.js >extension/html/rpc.js


# Android, iOS and the macOS packet tunnel are bound with sing-ffi (go tool sing-ffi, pinned in
# go.mod), from platform/ffi/ffi.json; the tags and ldflags come from here. sing-ffi needs
# ANDROID_NDK_HOME and kotlinc for Android, Xcode for Apple.
# sing-ffi passes an -overlay of its own and merges SING_FFI_OVERLAY into it (third_party/sing-ffi).
FFI_BUILD=SING_FFI_OVERLAY="$(SMALL_OVERLAY)" GOFLAGS="$(filter-out -overlay=%,$(SMALL_GOFLAGS))" go tool sing-ffi build platform/ffi/ffi.json --set "OUT=$(abspath $(BINDIR))" \
	--set "TAGS=$(TAGS)" --set "APPLE_TAGS=$(IOS_ADD_TAGS)" --set "MACOS_TAGS=$(MACOS_ADD_TAGS)" \
	--set "LDFLAGS=$(LDFLAGS)"

# sing-ffi compiles the Kotlin side of the AAR with kotlinc. Without one on the PATH, the pinned
# compiler (the version upstream sing-box builds libbox with) is downloaded once into .kotlinc.
KOTLIN_VERSION=2.4.10
KOTLIN_SHA256=473dd66c7a3ef4b182065b3da670466c1bf2773a9dbb0ed8b33a39fe9d4f876d
KOTLINC_HOME=$(abspath .kotlinc/kotlinc)

$(KOTLINC_HOME)/bin/kotlinc:
	mkdir -p .kotlinc
	curl -fsSL --retry 3 -o .kotlinc/kotlin.zip https://github.com/JetBrains/kotlin/releases/download/v$(KOTLIN_VERSION)/kotlin-compiler-$(KOTLIN_VERSION).zip
	echo "$(KOTLIN_SHA256)  .kotlinc/kotlin.zip" | sha256sum -c -
	rm -rf $(KOTLINC_HOME) && unzip -q -d .kotlinc .kotlinc/kotlin.zip && rm .kotlinc/kotlin.zip

.PHONY: kotlinc
kotlinc:
	@command -v kotlinc >/dev/null || $(MAKE) $(KOTLINC_HOME)/bin/kotlinc

android: prepare kotlinc
	mkdir -p $(BINDIR)
	PATH="$$PATH:$(KOTLINC_HOME)/bin" $(FFI_BUILD) --set "LDFLAGS=$(LDFLAGS) $(ANDROID_LDFLAGS)" --platform android

# Before Go 1.28, Go uses no AES and SHA-2 instructions on iOS; our sing-ffi turns them on (go.mod). It
# can not when go downloaded its toolchain by itself, so the last line checks the library.
# No heap sampling in the VPN's 50 MB: Go samples the first allocation there is, for which it makes a table of
# 1.4 MB, so only the link can turn it off. The rest are the settings go.mod's Go version gives by itself.
ios: LDFLAGS+=-X runtime.godebugDefault=$(shell go list -tags "$(TAGS)" -f '{{with .DefaultGODEBUG}}{{.}},{{end}}' ./cmd/main)memprofilerate=0
ios: prepare
	mkdir -p $(BINDIR)
	$(FFI_BUILD) --platform ios && \
	{ grep -rqF 'internal/cpu.sysctlEnabled' $(BINDIR)/HiddifyCore || { echo "the iOS library has no hardware AES: install the Go version of go.mod" >&2; exit 1; }; }

headers:
	go build -buildmode=c-archive -o $(BINDIR)/ ./platform/desktop2


webui:
	curl -L -o webui.zip  https://github.com/hiddify/Yacd-meta/archive/gh-pages.zip 
	unzip -d ./ -q webui.zip
	rm webui.zip
	rm -rf bin/webui
	mv Yacd-meta-gh-pages bin/webui

# The tests, without naive: cronet is a native library that a test run does not have.
.PHONY: test
test:
	go test -tags "$(COMMON_TAGS)" -ldflags=-checklinkname=0 ./v2/... github.com/hiddify/ray2sing/...

.PHONY: build
# Generates rsrc_windows_amd64.syso next to the Windows main packages. Go links
# .syso files automatically (only for GOOS=windows GOARCH=amd64 thanks to the suffix).
.PHONY: windows-winres
windows-winres:
	go install github.com/tc-hib/go-winres@$(GO_WINRES_VERSION)
	rm -f ./platform/desktop/rsrc_windows_*.syso ./cmd/launcher/*_windows_*.syso ./cmd/bydll/rsrc_windows_*.syso ./cmd/bydll/cli.syso
	echo "Windows PE file version: $(WIN_FILE_VERSION) (from $(VERSION))"
	$$(go env GOPATH)/bin/go-winres make --in ./release/winres/core.json --out ./platform/desktop/rsrc --arch amd64 --file-version "$(WIN_FILE_VERSION)" --product-version "$(WIN_FILE_VERSION)"
	$$(go env GOPATH)/bin/go-winres make --in ./release/winres/cli.json --out ./cmd/launcher/cli --arch amd64 --file-version "$(WIN_FILE_VERSION)" --product-version "$(WIN_FILE_VERSION)"
	$$(go env GOPATH)/bin/go-winres make --in ./release/winres/admin.json --out ./cmd/launcher/admin --arch amd64 --file-version "$(WIN_FILE_VERSION)" --product-version "$(WIN_FILE_VERSION)"
	$$(go env GOPATH)/bin/go-winres make --in ./release/winres/corelauncher.json --out ./cmd/launcher/core --arch amd64 --file-version "$(WIN_FILE_VERSION)" --product-version "$(WIN_FILE_VERSION)"
	ls -la ./platform/desktop/rsrc_windows_amd64.syso ./cmd/launcher/cli_windows_amd64.syso ./cmd/launcher/admin_windows_amd64.syso ./cmd/launcher/core_windows_amd64.syso

windows-amd64: prepare windows-winres
	# Remove only the Windows outputs: other targets (make android's hiddify-core.aar) share bin/.
	rm -rf $(BINDIR)/$(LIBNAME).dll $(BINDIR)/$(LIBNAME).h $(BINDIR)/libcronet.dll $(BINDIR)/$(WIN_CLINAME).exe $(BINDIR)/HiddifyCli.exe $(BINDIR)/HiddifyAdmin.exe $(BINDIR)/HiddifyCoreEngine.exe $(BINDIR)/core
	$(MAKE) BINDIR=$(BINDIR) fetch-libcronet-windows_amd64.dll
	env GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc  $(GOBUILDLIB_WINDOWS) -tags $(TAGS),$(WINDOWS_ADD_TAGS)   -o $(BINDIR)/$(LIBNAME).dll ./platform/desktop
	echo "core built, now building cli" 
	ls -R $(BINDIR)/
	# The launchers are one small C program (cmd/launcher/main.c) built three ways; each calls
	# parseCli() in the DLL. The former Go stub (cmd/bydll, still used on Linux) was flagged by ML
	# antivirus engines whatever its link flags; the C launcher scans clean. Each links its
	# go-winres .syso (icon, VERSIONINFO, manifest).
	x86_64-w64-mingw32-gcc -O2 -Wall -mconsole -o $(BINDIR)/$(WIN_CLINAME).exe ./cmd/launcher/main.c ./cmd/launcher/cli_windows_amd64.syso -L $(BINDIR) -l:$(LIBNAME).dll -lshell32
	# HiddifyAdmin.exe: GUI subsystem, requireAdministrator manifest and the app icon; the only
	# binary that triggers a UAC prompt (VPN service install).
	x86_64-w64-mingw32-gcc -O2 -Wall -mwindows -municode -DHIDDIFY_LAUNCHER_GUI -o $(BINDIR)/HiddifyAdmin.exe ./cmd/launcher/main.c ./cmd/launcher/admin_windows_amd64.syso -L $(BINDIR) -l:$(LIBNAME).dll -lshell32
	# HiddifyCoreEngine.exe: the proxy engine's process, GUI subsystem (no console window), shown as
	# Hiddify Core Engine with the core icon. It replaced core/Hiddify.exe, which shared the app's name.
	rm -rf $(BINDIR)/core
	x86_64-w64-mingw32-gcc -O2 -Wall -mwindows -municode -DHIDDIFY_LAUNCHER_GUI -o $(BINDIR)/HiddifyCoreEngine.exe ./cmd/launcher/main.c ./cmd/launcher/core_windows_amd64.syso -L $(BINDIR) -l:$(LIBNAME).dll -lshell32
	if [ ! -f $(BINDIR)/$(LIBNAME).dll -o ! -f $(BINDIR)/$(WIN_CLINAME).exe -o ! -f $(BINDIR)/HiddifyAdmin.exe -o ! -f $(BINDIR)/HiddifyCoreEngine.exe -o ! -f $(BINDIR)/libcronet.dll ]; then \
		echo "Error: $(LIBNAME).dll, $(WIN_CLINAME).exe, HiddifyAdmin.exe, HiddifyCoreEngine.exe or libcronet.dll missing"; \
		exit 1; \
	fi

# 	make webui
	



# Prebuilt libcronet from cronet-go's lib/<os>_<arch>/ (same as upstream sing-box CI).
# Usage: make fetch-libcronet-windows_amd64.dll
fetch-libcronet-%:
	rm -rf $(BINDIR)/.cronet-go-lib
	git init -q $(BINDIR)/.cronet-go-lib
	git -C $(BINDIR)/.cronet-go-lib remote add origin https://github.com/sagernet/cronet-go.git
	git -C $(BINDIR)/.cronet-go-lib sparse-checkout set --no-cone "/lib/$(basename $*)/libcronet$(suffix $*)"
	git -C $(BINDIR)/.cronet-go-lib fetch -q --depth=1 --filter=blob:none origin $(CRONET_GO_VERSION)
	git -C $(BINDIR)/.cronet-go-lib checkout -q FETCH_HEAD
	cp $(BINDIR)/.cronet-go-lib/lib/$(basename $*)/libcronet$(suffix $*) $(BINDIR)/
	rm -rf $(BINDIR)/.cronet-go-lib

cronet-%:
	$(MAKE) ARCH=$* build-cronet

build-cronet:
# 	rm -rf $(CRONET_DIR)
	git init $(CRONET_DIR) || echo "dir exist"
	cd $(CRONET_DIR) && \
	git remote add origin https://github.com/sagernet/cronet-go.git ||echo "remote exist"; \
	git fetch --depth=1 origin $(CRONET_GO_VERSION) && \
	git checkout FETCH_HEAD && \
	git submodule update --init --recursive --depth=1 && \
	if [ "$${VARIANT}" = "musl" ]; then \
		go run ./cmd/build-naive --target=linux/$(ARCH) --libc=musl download-toolchain && \
		go run ./cmd/build-naive --target=linux/$(ARCH) --libc=musl env > cronet.env; \
	else \
		go run ./cmd/build-naive --target=linux/$(ARCH) download-toolchain && \
		go run ./cmd/build-naive --target=linux/$(ARCH) env > cronet.env; \
	fi

################################
# Generic Linux Builder
################################
linux-%:
	$(MAKE) ARCH=$* build-linux

define load_cronet_env
set -a; \
while IFS= read -r line; do \
    key=$${line%%=*}; \
    value=$${line#*=}; \
    export "$$key=$$value"; \
	echo "$$key=$$value"; \
done < $(CRONET_DIR)/cronet.env; \
set +a;
endef

build-linux: prepare
	mkdir -p $(BINDIR)/lib

	$(load_cronet_env)
	FINAL_TAGS=$(TAGS); \
	if [ "$${VARIANT}" = "musl" ]; then \
		FINAL_TAGS=$${FINAL_TAGS},with_musl; \
	elif [ "$${VARIANT}" = "purego" ]; then \
		FINAL_TAGS="$${FINAL_TAGS},with_purego"; \
	fi; \
	echo "FinalTags: $$FINAL_TAGS"; \
	GOOS=linux GOARCH=$(ARCH) $(GOBUILDLIB) -tags $${FINAL_TAGS} -o $(BINDIR)/lib/$(LIBNAME).so ./platform/desktop ;\
	
	echo "Core library built, now building CLI with CGO linking to core library"
	mkdir lib
	cp $(BINDIR)/lib/$(LIBNAME).so ./lib/$(LIBNAME).so

	# Linked by name, not as ./lib/...: a path in DT_NEEDED is resolved against the working directory,
	# so the CLI failed to start anywhere but its own folder (the root VPN service runs it from its data
	# directory). By name, the $$ORIGIN/lib runpath finds the library wherever it is started.
	GOOS=linux GOARCH=$(ARCH) CGO_LDFLAGS="-L./lib -l:$(LIBNAME).so -Wl,-rpath,\$$ORIGIN/lib -fuse-ld=lld" $(GOBUILDSRV) -o $(BINDIR)/$(CLINAME) ./cmd/bydll
	
	rm -rf ./lib/*.so
	chmod +x $(BINDIR)/$(CLINAME)
	if [ ! -f $(BINDIR)/lib/$(LIBNAME).so -o ! -f $(BINDIR)/$(CLINAME) ]; then \
		echo "Error: $(LIBNAME).so or $(CLINAME) not built"; \
		ls -R $(BINDIR); \
		exit 1; \
	fi
# 	make webui


linux-custom: prepare  install_cronet
	mkdir -p $(BINDIR)/
	#env GOARCH=mips $(GOBUILDSRV) -o $(BINDIR)/$(CLINAME) ./cmd/
	$(load_cronet_env)
	go build -ldflags="$(LDFLAGS)" -trimpath -tags $(CLI_TAGS) -o $(BINDIR)/$(CLINAME) ./cmd/main
	chmod +x $(BINDIR)/$(CLINAME)
	make webui

macos-amd64:
	env GOOS=darwin GOARCH=amd64 CGO_CFLAGS="-mmacosx-version-min=13.0 -O2" CGO_LDFLAGS="-mmacosx-version-min=13.0 -O2 -Wl,-no_warn_duplicate_libraries" CGO_ENABLED=1 go build $(SMALL_GOFLAGS) -trimpath -ldflags="$(EMBED_LDFLAGS)" -tags $(call tags,$(TAGS) $(MACOS_ADD_TAGS)) -buildmode=c-shared -o $(BINDIR)/$(LIBNAME)-amd64.dylib ./platform/desktop
macos-arm64:
	env GOOS=darwin GOARCH=arm64 CGO_CFLAGS="-mmacosx-version-min=13.0 -O2" CGO_LDFLAGS="-mmacosx-version-min=13.0 -O2 -Wl,-no_warn_duplicate_libraries" CGO_ENABLED=1 go build $(SMALL_GOFLAGS) -trimpath -ldflags="$(EMBED_LDFLAGS)" -tags $(call tags,$(TAGS) $(MACOS_ADD_TAGS)) -buildmode=c-shared -o $(BINDIR)/$(LIBNAME)-arm64.dylib ./platform/desktop

# Packet-tunnel / system-extension bind: the macOS VPN mode, so the same tags as the macOS dylib.
.PHONY: macos-tunnel
macos-tunnel:
	mkdir -p $(BINDIR)
	$(FFI_BUILD) --platform macos

macos: prepare macos-amd64 macos-arm64 macos-tunnel
	
	lipo -create $(BINDIR)/$(LIBNAME)-amd64.dylib $(BINDIR)/$(LIBNAME)-arm64.dylib -output $(BINDIR)/$(LIBNAME).dylib
	cp $(BINDIR)/$(LIBNAME).dylib ./$(LIBNAME).dylib 
	mv $(BINDIR)/$(LIBNAME)-arm64.h $(BINDIR)/desktop.h 
	test -d $(BINDIR)/HiddifyTunnelCore
	# env GOOS=darwin GOARCH=amd64 CGO_CFLAGS="-mmacosx-version-min=10.15" CGO_LDFLAGS="-mmacosx-version-min=10.15" CGO_LDFLAGS="bin/$(LIBNAME).dylib"  CGO_ENABLED=1 $(GOBUILDSRV)  -o $(BINDIR)/$(CLINAME) ./cmd/bydll
	# rm ./$(LIBNAME).dylib
	# chmod +x $(BINDIR)/$(CLINAME)

# Current host arch only; skips the tunnel/admin-bg xcframework (faster local Flutter runs).
.PHONY: macos-lite
macos-lite: prepare
	mkdir -p $(BINDIR)
	@arch=$$(uname -m); \
	if [ "$$arch" = "arm64" ]; then \
		$(MAKE) macos-arm64; \
		cp $(BINDIR)/$(LIBNAME)-arm64.dylib $(BINDIR)/$(LIBNAME).dylib; \
		mv $(BINDIR)/$(LIBNAME)-arm64.h $(BINDIR)/desktop.h; \
	elif [ "$$arch" = "x86_64" ]; then \
		$(MAKE) macos-amd64; \
		cp $(BINDIR)/$(LIBNAME)-amd64.dylib $(BINDIR)/$(LIBNAME).dylib; \
		mv $(BINDIR)/$(LIBNAME)-amd64.h $(BINDIR)/desktop.h; \
	else \
		echo "unsupported macOS arch: $$arch" >&2; exit 1; \
	fi
	cp $(BINDIR)/$(LIBNAME).dylib ./$(LIBNAME).dylib


prepare: 
	go mod tidy

# Print a Makefile variable, e.g. `make -s print-CLI_TAGS` (used by CI).
print-%:
	@echo '$($*)'

# OpenWrt packages of an already built CLI binary, for one OpenWrt architecture:
#   make openwrt-packages WRT_ARCH=x86_64 WRT_BINARY=bin/HiddifyCli WRT_VERSION=5.3.0
# The .apk needs apk-tools 3 (`apk mkpkg`) on the PATH; without it only the .ipk is built.
WRT_ARCH ?= x86_64
WRT_BINARY ?= $(BINDIR)/$(CLINAME)
WRT_VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --abbrev=0 2>/dev/null || echo 0.0.0)
.PHONY: openwrt-packages
openwrt-packages:
	release/openwrt/build-ipk.sh $(WRT_ARCH) $(WRT_VERSION) $(WRT_BINARY) $(BINDIR)/openwrt/$(WRT_ARCH)/hiddify-core_$(patsubst v%,%,$(WRT_VERSION))_$(WRT_ARCH).ipk
	command -v apk >/dev/null && release/openwrt/build-apk.sh $(WRT_ARCH) $(WRT_VERSION) $(WRT_BINARY) $(BINDIR)/openwrt/$(WRT_ARCH) || echo "apk-tools 3 not found: .apk skipped"
	release/openwrt/make-feed.sh $(BINDIR)/openwrt/$(WRT_ARCH)

clean:
	rm $(BINDIR)/*




.PHONY: release
release: # Create a new tag for release.	
	@bash -c '.github/change_version.sh'
	


