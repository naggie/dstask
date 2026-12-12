{
  description = "dstask - single binary terminal-based TODO manager";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      version = "1.2.0";
      forAllSystems = nixpkgs.lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
    in
    {
      packages = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.buildGoModule {
            pname = "dstask";
            inherit version;
            src = ./.;

            # To update after changing go.mod/go.sum:
            #   1. Set vendorHash = pkgs.lib.fakeHash;
            #   2. Run `nix build` and let it fail
            #   3. Copy the "got" hash from the error into vendorHash
            vendorHash = "sha256-bGqnBBOpBl3JOMzV1zh+wpqNStFP4q+dvMdfmUFi99s=";

            subPackages = [ "cmd/dstask" "cmd/dstask-import" ];

            ldflags = [
              "-s"
              "-w"
              "-X github.com/naggie/dstask.GIT_COMMIT=${self.shortRev or "dirty"}"
              "-X github.com/naggie/dstask.VERSION=${version}"
            ];

            meta = with pkgs.lib; {
              description = "Single binary terminal-based TODO manager";
              homepage = "https://github.com/naggie/dstask";
              license = licenses.mit;
              mainProgram = "dstask";
            };
          };
        });

      devShells = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell {
            packages = with pkgs; [
              go
              golangci-lint
            ];
          };
        });
    };
}
