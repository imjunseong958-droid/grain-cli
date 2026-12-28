import GrainCliProofs

open GrainCliProofs

private def boolJson (b : Bool) : String :=
  if b then "true" else "false"

private def depthJson (d : Nat) : String :=
  s!"\{\"input\":{d},\"clamped\":{clampTreeDepth d}}"

private def chebJson (d : Nat) : String :=
  s!"\{\"input\":{d},\"clamped\":{clampChebDegree d}}"

private def burnsideJson (k : String) : String :=
  s!"\{\"kind\":\"{k}\",\"valid\":{boolJson (isValidBurnsideKind k)}}"

private def cmdJson (c : String) : String :=
  s!"\{\"cmd\":\"{c}\",\"valid\":{boolJson (isValidCommandGroup c)}}"

private def transportJson (t : String) : String :=
  s!"\{\"mode\":\"{t}\",\"valid\":{boolJson (isValidTransport t)}}"

def main : IO Unit := do
  let depths := [0, 1, 5, 10, 42]
  let chebs := [0, 3, 4, 160, 256, 512]
  let kinds := ["necklace", "cube", "graph", "invalid"]
  let cmds := [
    "version", "ping", "health", "verify", "daemon",
    "agent", "verifier", "kernel", "swe", "pcwc",
    "fock", "site", "port", "audio", "physics", "vision", "lang", "sym", "prover",
    "geo", "alg", "logic", "mem", "rpc", "sgd_train"
  ]
  let transports := ["stdio", "unix", "tcp", "http"]
  let out :=
    "{\n" ++
    s!"  \"cli_version_serial\": \"{cliVersionSerial}\",\n" ++
    s!"  \"protocol_version\": \"{protocolVersion}\",\n" ++
    "  \"clamp_tree_depth\": [" ++ String.intercalate "," (depths.map depthJson) ++ "],\n" ++
    "  \"clamp_cheb_degree\": [" ++ String.intercalate "," (chebs.map chebJson) ++ "],\n" ++
    "  \"burnside_kinds\": [" ++ String.intercalate "," (kinds.map burnsideJson) ++ "],\n" ++
    "  \"command_groups\": [" ++ String.intercalate "," (cmds.map cmdJson) ++ "],\n" ++
    "  \"transports\": [" ++ String.intercalate "," (transports.map transportJson) ++ "]\n" ++
    "}\n"
  IO.print out
