{
  bootstrap ? false,
}:
let
  sources = import ./nix/sources.nix;
  pkgs = import sources.nixpkgs { };
  go = import ./nix/go.nix { inherit pkgs; };
  chart = import ./nix/chart.nix { inherit pkgs; };
in
pkgs.mkShell {
  name = "hostpath-shell";
  inputsFrom = [ go ];
  buildInputs =
    chart.buildInputs
    ++ (with pkgs; [
      cacert
      crane
      curl
      git
      gnumake
      jq
      kubectl
      nixfmt
      nixos-shell
      util-linux
      which
    ])
    ++ pkgs.lib.optional (builtins.getEnv "IN_NIX_SHELL" == "pure") pkgs.docker-client;

  shellHook = ''
    if [ "${toString bootstrap}" = "1" ]; then make bootstrap; fi
  '';
}
