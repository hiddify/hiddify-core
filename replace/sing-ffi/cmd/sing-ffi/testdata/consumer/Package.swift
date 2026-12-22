// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Consumer",
    platforms: [.macOS(.v13)],
    dependencies: [.package(path: "Catalog")],
    targets: [.executableTarget(name: "Consumer", dependencies: ["Catalog"])]
)
