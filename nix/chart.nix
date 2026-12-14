{
  pkgs ? import (import ./sources.nix).nixpkgs { },
}:
pkgs.mkShellNoCC {
  name = "hostpath-chart-shell";
  buildInputs = with pkgs; [
    chart-testing
    kubernetes-helm
    semver-tool
    yq-go
  ];

  shellHook = import ./common.nix;
}
