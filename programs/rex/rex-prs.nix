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
  subPackages = [ "cmd/rex-prs" ];
  vendorHash = "sha256-53de9XittBod+sKyaRtE/akHdNGvHsuwkXSTNvQmWao=";

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    wrapProgram "$out/bin/rex-prs" --prefix PATH : ${
      lib.makeBinPath [
        gh
        git
      ]
    }
  '';
}
