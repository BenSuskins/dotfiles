{
  buildGoModule,
  gh,
  git,
  lib,
  makeWrapper,
}:

buildGoModule {
  pname = "rex-prs";
  version = "0.1.0";

  src = ./.;
  subPackages = [
    "cmd/rex-ideas"
    "cmd/rex-plans"
    "cmd/rex-prs"
    "cmd/rex-today"
  ];
  vendorHash = "sha256-53de9XittBod+sKyaRtE/akHdNGvHsuwkXSTNvQmWao=";

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    for program in rex-ideas rex-plans rex-prs rex-today; do
      wrapProgram "$out/bin/$program" --prefix PATH : ${
        lib.makeBinPath [
          gh
          git
        ]
      }
    done
  '';
}
