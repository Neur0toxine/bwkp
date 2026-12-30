cask "bwkp" do
  arch arm: "arm64", intel: "amd64"

  version "0.2.0" # x-release-please-version
  sha256 arm:          "a6391e950f5711789aa8c4fe32c76cba1aeb7709387cdaf2d77df8f623df558c", # bwkp-release-arm64
         arm64_linux:  "a6391e950f5711789aa8c4fe32c76cba1aeb7709387cdaf2d77df8f623df558c",
         x86_64:       "d4b97d21ccfe0971ee698d32708ccb6cd6205477b8d35242c13e2d4c6bc275bc", # bwkp-release-amd64
         x86_64_linux: "d4b97d21ccfe0971ee698d32708ccb6cd6205477b8d35242c13e2d4c6bc275bc"

  url "https://github.com/Neur0toxine/bwkp/releases/download/v#{version}/bwkp_v#{version}_macos-#{arch}.tar.gz"
  name "bwkp"
  desc "Transfer records between Bitwarden or Vaultwarden and KeePassXC"
  homepage "https://github.com/Neur0toxine/bwkp"

  depends_on macos: ">= :ventura"

  binary "bwkp"
end
