{
  buildGoModule,
  gh,
  lib,
  makeWrapper,
  commandName ? "rex-prs",
  runtimePackages ? [ gh ],
}:

buildGoModule {
  pname = commandName;
  version = "0.1.0";

  src = ../../programs/rex;
  subPackages = [ "cmd/${commandName}" ];
  vendorHash = "sha256-cAMhZMEdAZpr98yCyIxnaavtr3kPVPntj0qj+52zUZs=";

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    wrapProgram "$out/bin/${commandName}" --prefix PATH : ${lib.makeBinPath runtimePackages}
  '';
}
