{
  # Generated from contrib/binary-flake.nix.in on main by
  # contrib/promote-stable (stable, bin-vX.Y.Z; once per release) and
  # contrib/publish-unstable (unstable; once per build). Do not edit.
  description = "wip unstable v0.5.6-2-g53b4d4d, prebuilt binaries";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/ac62194c3917d5f474c1a844b6fd6da2db95077d";

  outputs = { self, nixpkgs }:
    let
      version = "0.5.6-2-g53b4d4d";

      # Each build publishes these binaries and no others, so other
      # systems get no package here. To build from source, use the flake
      # on main or at a release tag instead of this branch.
      assets = {
        x86_64-linux = { name = "wip-linux-amd64"; hash = "sha256-l+0jwGUHcEP2tlBW4JnINIWnjM9q3Az7ca7YhyQWJf4="; };
        aarch64-darwin = { name = "wip-darwin-arm64"; hash = "sha256-TJE5bFuYN0jmMoesfeGvf0cKH3P0HAVWOKTubxRREkA="; };
      };

      forEachSystem = nixpkgs.lib.genAttrs (builtins.attrNames assets);
    in
    {
      packages = forEachSystem (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          asset = assets.${system};
        in
        {
          default = pkgs.stdenvNoCC.mkDerivation {
            pname = "wip";
            inherit version;
            src = pkgs.fetchurl {
              url = "https://github.com/procrastivity/wip/releases/download/unstable-202612160042-53b4d4d/${asset.name}";
              inherit (asset) hash;
            };
            dontUnpack = true;
            # The binary embeds its assets, so the share/ tree that the
            # source flake installs is not needed here.
            installPhase = ''
              runHook preInstall
              install -Dm755 "$src" "$out/bin/wip"
              runHook postInstall
            '';
            meta = {
              mainProgram = "wip";
              platforms = [ system ];
              sourceProvenance = [ nixpkgs.lib.sourceTypes.binaryNativeCode ];
            };
          };
        });

      overlays.default = final: prev: {
        "wip" = self.packages.${prev.system}.default;
      };
    };
}
