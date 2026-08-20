# Homebrew formula for claude-readout.
# Install from the tap: brew install SteveVitali/tap/claude-readout
#
# This is the in-repo copy, kept for readability and review. The authoritative
# copy is written to SteveVitali/homebrew-tap by GoReleaser at tag time
# (see .goreleaser.yaml `brews:`), which is also what fills in the real
# `version`, `url` and `sha256` values. The PENDING_RELEASE digests below are
# placeholders until v0.1.0 is released; `scripts/release-check.sh` asserts that
# everything *else* here still matches what GoReleaser generates.
class ClaudeReadout < Formula
  desc "Terminal-aware status line for Claude Code"
  homepage "https://github.com/SteveVitali/claude-readout"
  version "0.1.0"
  license "MIT"

  on_macos do
    if Hardware::CPU.intel?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.1.0/claude-readout_0.1.0_darwin_amd64.tar.gz"
      sha256 "PENDING_RELEASE"

      def install
        bin.install "claude-readout"
      end
    end
    if Hardware::CPU.arm?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.1.0/claude-readout_0.1.0_darwin_arm64.tar.gz"
      sha256 "PENDING_RELEASE"

      def install
        bin.install "claude-readout"
      end
    end
  end

  on_linux do
    if Hardware::CPU.intel? && Hardware::CPU.is_64_bit?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.1.0/claude-readout_0.1.0_linux_amd64.tar.gz"
      sha256 "PENDING_RELEASE"

      def install
        bin.install "claude-readout"
      end
    end
    if Hardware::CPU.arm? && Hardware::CPU.is_64_bit?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.1.0/claude-readout_0.1.0_linux_arm64.tar.gz"
      sha256 "PENDING_RELEASE"

      def install
        bin.install "claude-readout"
      end
    end
  end

  test do
    system "#{bin}/claude-readout", "version"
  end
end
