// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "FridayCalls",
    platforms: [.iOS(.v16)],
    products: [.library(name: "FridayCalls", targets: ["FridayCalls"])],
    targets: [.target(name: "FridayCalls")]
)
