class Mestrion < Formula
  desc "Portable backup and TUI for AI coding agents"
  homepage "https://github.com/winstonajr/mestrion"
  version "0.2.0"
  license "MIT"

  on_macos do
    on_intel do
      url "https://github.com/winstonajr/mestrion/releases/download/v#{version}/mestrion_#{version}_darwin_amd64.tar.gz"
      sha256 "c7934c5fab4014406987cb3c52017ac4fcf88525df803f36811f92181740dcc4"
    end
    on_arm do
      url "https://github.com/winstonajr/mestrion/releases/download/v#{version}/mestrion_#{version}_darwin_arm64.tar.gz"
      sha256 "5c9398a9dcce33e4d1ca03bc8df51afecbb9a7df3d42f6735fda6f0154375d41"
    end
  end

  on_linux do
    on_intel do
      url "https://github.com/winstonajr/mestrion/releases/download/v#{version}/mestrion_#{version}_linux_amd64.tar.gz"
      sha256 "a36128e9b50f52dec84b34384fee4b7150fc55ff4635b2e94c69d4652bfb7e59"
    end
    on_arm do
      url "https://github.com/winstonajr/mestrion/releases/download/v#{version}/mestrion_#{version}_linux_arm64.tar.gz"
      sha256 "60b13a1d1e8ac6341415c67bc8ff1d7ec526c5ad634bf4566b1d17f9b8b16e1e"
    end
  end

  def install
    bin.install "mestrion/mestrion"
    bin.install_symlink "mestrion" => "msn"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/mestrion --version")
    assert_predicate bin/"msn", :exist?
  end
end
