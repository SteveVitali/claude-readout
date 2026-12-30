# Homebrew formula for claude-readout.
# Install from the tap: brew install SteveVitali/tap/claude-readout
#
# This is the in-repo copy, kept for readability and review. The authoritative
# copy is written to SteveVitali/homebrew-tap by GoReleaser at tag time
# (see .goreleaser.yaml `brews:`), which is also what fills in the real
# `version`, `url` and `sha256` values. The digests below are those of the
# published v0.2.0 release; `scripts/release-check.sh` asserts that everything
# else here still matches what GoReleaser generates.
class ClaudeReadout < Formula
  desc "Terminal-aware status line for Claude Code"
  homepage "https://github.com/SteveVitali/claude-readout"
  version "0.2.0"
  license "MIT"

  on_macos do
    if Hardware::CPU.intel?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.2.0/claude-readout_0.2.0_darwin_amd64.tar.gz"
      sha256 "0ca2de203e06d5a31776837874b24ddd129b4f66ea21b31363e9a45668fcaed1"

      def install
        bin.install "claude-readout"
      end
    end
    if Hardware::CPU.arm?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.2.0/claude-readout_0.2.0_darwin_arm64.tar.gz"
      sha256 "cfe0d9fa6f6e21373f82586eb7e1951e82a1df8dcde77ff95a64511ede8f43a0"

      def install
        bin.install "claude-readout"
      end
    end
  end

  on_linux do
    if Hardware::CPU.intel? && Hardware::CPU.is_64_bit?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.2.0/claude-readout_0.2.0_linux_amd64.tar.gz"
      sha256 "aa5a21be2c97f39a179c49bd6b4008861c31a2db64b6681f5ecad08aaf909916"

      def install
        bin.install "claude-readout"
      end
    end
    if Hardware::CPU.arm? && Hardware::CPU.is_64_bit?
      url "https://github.com/SteveVitali/claude-readout/releases/download/v0.2.0/claude-readout_0.2.0_linux_arm64.tar.gz"
      sha256 "c827b7d35e1e43871c3b887a4f0e5d696c91ed3054331b5aa4b98100e4247097"

      def install
        bin.install "claude-readout"
      end
    end
  end

  test do
    system "#{bin}/claude-readout", "version"
  end
end
