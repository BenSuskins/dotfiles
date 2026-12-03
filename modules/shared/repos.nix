{
  buildGoModule,
  gh,
  git,
  lib,
  makeWrapper,
}:

buildGoModule {
  pname = "repos";
  version = "0.1.0";

  src = ../../programs/repos;
  vendorHash = "sha256-R01AosSVZiFqonKUW9F9W8OnDzDQy3BlLZ3SlKKcJFg=";

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    wrapProgram "$out/bin/repos" --prefix PATH : ${
      lib.makeBinPath [
        git
        gh
      ]
    }
  '';
}
