/-
The cdlock broker executor, as the open specification describes it
(docs/broker.md). The executor runs in the customer's account. It receives
work orders from TestifySec's control plane and uses a cloud credential only
when the work order carries signatures from keys the customer pinned at
install: a threshold of policy roots, and a quorum of the environment's
approvers over the exact deploy intent.

Signatures are symbolic. A `Sig k m` is evidence that the holder of key `k`
signed `m`; the threat model (Theorems.lean) says which signatures an
adversary can produce.
-/
namespace Broker

abbrev Key := Nat
abbrev Nonce := Nat
abbrev Time := Nat
abbrev Env := String
abbrev Verb := String
abbrev Target := String

/-- One deploy, as people approve it. -/
structure Intent where
  env : Env
  verb : Verb
  target : Target
  artifact : Nat
  notAfter : Time
  nonce : Nonce
  deriving DecidableEq, Repr

/-- A policy rule: this verb may change this target in this environment. -/
structure Rule where
  env : Env
  verb : Verb
  target : Target
  deriving DecidableEq, Repr

structure Policy where
  version : Nat
  rules : List Rule
  deriving DecidableEq, Repr

inductive Msg where
  | policy (p : Policy)
  | intent (i : Intent)
  deriving DecidableEq, Repr

structure Sig where
  key : Key
  msg : Msg
  deriving DecidableEq, Repr

/-- What the customer pins when they install the executor. TestifySec cannot
change it: it is part of the customer's stack. -/
structure Config where
  policyRoots : List Key
  policyThreshold : Nat
  approvers : Env → List Key
  quorum : Env → Nat

/-- What arrives from the control plane. Every field may be forged. -/
structure WorkOrder where
  policy : Policy
  policySigs : List Sig
  intent : Intent
  approvals : List Sig

/-- The distinct keys, among `allowed`, that signed `m` in `sigs`.
Duplicates of one key's signature count once. -/
def signers (m : Msg) (allowed : List Key) (sigs : List Sig) : List Key :=
  ((sigs.filter (fun s => s.msg == m && allowed.contains s.key)).map Sig.key).eraseDups

def policySigned (c : Config) (w : WorkOrder) : Bool :=
  decide (1 ≤ c.policyThreshold) &&
  decide (c.policyThreshold ≤ (signers (.policy w.policy) c.policyRoots w.policySigs).length)

def intentApproved (c : Config) (w : WorkOrder) : Bool :=
  decide (1 ≤ c.quorum w.intent.env) &&
  decide (c.quorum w.intent.env ≤ (signers (.intent w.intent) (c.approvers w.intent.env) w.approvals).length)

def allowedByPolicy (w : WorkOrder) : Bool :=
  w.policy.rules.contains ⟨w.intent.env, w.intent.verb, w.intent.target⟩

/-- The executor's whole decision. A threshold or quorum of zero refuses:
the executor fails closed on a bad configuration. -/
def accepts (c : Config) (used : List Nonce) (now : Time) (w : WorkOrder) : Bool :=
  policySigned c w && intentApproved c w && allowedByPolicy w &&
  decide (now ≤ w.intent.notAfter) && !(used.contains w.intent.nonce)

/-- What the control plane is told. It has no credential field. -/
structure Report where
  nonce : Nonce
  ok : Bool
  deriving DecidableEq, Repr

inductive Event where
  /-- The credential is used, once, against the intent's target. -/
  | useCred (nonce : Nonce) (target : Target) (secret : Nat)
  /-- A report goes back to the control plane. -/
  | report (r : Report)
  deriving DecidableEq, Repr

/-- Executor state. `secret` stands for the credential the executor mints
from the customer's own workload identity for this request. -/
structure State where
  used : List Nonce
  now : Time
  secret : Nat

def step (c : Config) (s : State) (w : WorkOrder) : State × List Event :=
  if accepts c s.used s.now w then
    ({ s with used := w.intent.nonce :: s.used },
     [.useCred w.intent.nonce w.intent.target s.secret, .report ⟨w.intent.nonce, true⟩])
  else
    (s, [.report ⟨w.intent.nonce, false⟩])

/-- A sequence of work orders. The credential is re-minted for each request
by `mint`, which the control plane cannot observe. -/
def run (c : Config) (mint : Nat → Nat) : State → List WorkOrder → State × List Event
  | s, [] => (s, [])
  | s, w :: ws =>
    let (s', e) := step c { s with secret := mint s.used.length } w
    let (s'', es) := run c mint s' ws
    (s'', e ++ es)

/-- Everything the control plane observes. -/
def controlView : List Event → List Report
  | [] => []
  | .report r :: es => r :: controlView es
  | .useCred .. :: es => controlView es

/-- How many times the credential was used for `n`. -/
def uses (n : Nonce) : List Event → Nat
  | [] => 0
  | .useCred m _ _ :: es => (if m = n then 1 else 0) + uses n es
  | .report _ :: es => uses n es

end Broker
