// swift-tools-version: 6.2

import PackageDescription

let package = Package(
    name: "ProtonTermBridge",
    platforms: [
        .macOS(.v13)
    ],
    products: [
        .library(
            name: "ProtonTermBridge",
            type: .static,
            targets: ["ProtonTermBridge"]
        )
    ],
    dependencies: [
        .package(url: "https://github.com/migueldeicaza/SwiftTerm.git", exact: "1.99.6")
    ],
    targets: [
        .target(
            name: "ProtonTermBridge",
            dependencies: [
                .product(name: "SwiftTerm", package: "SwiftTerm")
            ],
            path: "Sources/ProtonTermBridge"
        )
    ]
)
