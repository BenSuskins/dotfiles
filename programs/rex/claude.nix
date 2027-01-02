# Claude Code, with a hook that hands each finished plan to the Plans block in
# Rex. The flag adds to the user's own settings and changes no file of theirs.
{
  claude-code,
  makeWrapper,
  rexPrs,
  symlinkJoin,
  writeText,
}:

let
  plans = {
    type = "command";
    command = "${rexPrs}/bin/rex-plans --hook";
    timeout = 604800; # Plans can wait for a week.
  };
  onPlan = {
    matcher = "ExitPlanMode";
    hooks = [ plans ];
  };
  settings = writeText "claude-plan-hooks.json" (
    builtins.toJSON {
      hooks = {
        PermissionRequest = [ onPlan ];
        PostToolUse = [ onPlan ];
        Stop = [ { hooks = [ plans ]; } ];
      };
    }
  );
in
symlinkJoin {
  name = "claude-code-with-plans-${claude-code.version}";
  paths = [ claude-code ];
  nativeBuildInputs = [ makeWrapper ];
  postBuild = ''
    wrapProgram "$out/bin/claude" --add-flags "--settings ${settings}"
  '';
  meta.mainProgram = "claude";
}
