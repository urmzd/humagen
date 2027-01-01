// swift-tools-version: 6.0
import PackageDescription

let package = Package(
  name: "HumagenKit",
  platforms: [.iOS(.v18), .macOS(.v15)],
  products: [.library(name: "HumagenKit", targets: ["HumagenKit"])],
  targets: [
    .target(name: "HumagenKit"),
    .testTarget(name: "HumagenKitTests", dependencies: ["HumagenKit"]),
  ]
)
