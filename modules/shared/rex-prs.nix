{
  buildGoModule,
  gh,
  lib,
  makeWrapper,
}:

buildGoModule {
  pname = "rex-prs";
  version = "0.1.0";

  src = ../../programs/rex;
  subPackages = [ "cmd/rex-prs" ];
  vendorHash = "sha256-eC3vr0xzqJoVAd0B1scMXsdAHMHaIL0xD7DbvkComig=";

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    wrapProgram "$out/bin/rex-prs" --prefix PATH : ${lib.makeBinPath [ gh ]}
  '';
}
