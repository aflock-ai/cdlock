/-
Concrete cases, checked by evaluation. The last one is the trap the design
avoids: an executor that trusts approvals chaining to TestifySec's platform
CA lets a compromised TestifySec cause a deploy.
-/
import Broker.Model

namespace Broker

def intent0 : Intent :=
  { env := "production", verb := "aws-deploy", target := "prod/api",
    artifact := 0x9f2c, notAfter := 100, nonce := 7 }

def policy0 : Policy :=
  { version := 1, rules := [⟨"production", "aws-deploy", "prod/api"⟩] }

/-- The customer pins policy roots 1 and 2 (threshold 2) and approvers
10, 11, 12 for production (quorum 2). Key 99 is TestifySec's platform CA. -/
def cfg : Config :=
  { policyRoots := [1, 2], policyThreshold := 2,
    approvers := fun e => if e = "production" then [10, 11, 12] else [],
    quorum := fun _ => 2 }

def policySigs0 : List Sig := [⟨1, .policy policy0⟩, ⟨2, .policy policy0⟩]

def order (approvals : List Sig) (i : Intent := intent0) : WorkOrder :=
  { policy := policy0, policySigs := policySigs0, intent := i, approvals := approvals }

/-- Two distinct approvers: accepted. -/
example : accepts cfg [] 50 (order [⟨10, .intent intent0⟩, ⟨11, .intent intent0⟩]) = true := by decide

/-- One approver's signature presented twice does not make a quorum of two. -/
example : accepts cfg [] 50 (order [⟨10, .intent intent0⟩, ⟨10, .intent intent0⟩]) = false := by decide

/-- Approvals for a different deploy do not carry over. -/
example : accepts cfg [] 50
    (order [⟨10, .intent { intent0 with target := "prod/other" }⟩, ⟨11, .intent intent0⟩]) = false := by decide

/-- Expired. -/
example : accepts cfg [] 101 (order [⟨10, .intent intent0⟩, ⟨11, .intent intent0⟩]) = false := by decide

/-- Already used. -/
example : accepts cfg [7] 50 (order [⟨10, .intent intent0⟩, ⟨11, .intent intent0⟩]) = false := by decide

/-- A target the signed policy does not allow, even with a full quorum. -/
example : accepts cfg [] 50
    (order [⟨10, .intent { intent0 with target := "prod/db" }⟩, ⟨11, .intent { intent0 with target := "prod/db" }⟩]
      (i := { intent0 with target := "prod/db" })) = false := by decide

/-- TestifySec's CA key and any key it invents count for nothing. -/
example : accepts cfg [] 50 (order [⟨99, .intent intent0⟩, ⟨98, .intent intent0⟩]) = false := by decide

/-! ### The trap: trusting the platform CA

A naive executor accepts any approver whose certificate chains to the
platform CA. Whoever holds that CA can certify a key of their own. -/

/-- Approver keys the naive executor accepts: anything the CA certified. -/
def naiveApprover (certified : List Key) (k : Key) : Bool := certified.contains k

def acceptsNaive (c : Config) (certified : List Key) (used : List Nonce) (now : Time) (w : WorkOrder) : Bool :=
  policySigned c w &&
  decide (c.quorum w.intent.env ≤
    ((w.approvals.filter (fun s => s.msg == .intent w.intent && naiveApprover certified s.key)).map Sig.key).eraseDups.length) &&
  allowedByPolicy w && decide (now ≤ w.intent.notAfter) && !(used.contains w.intent.nonce)

/-- A compromised TestifySec certifies two keys it holds (98, 97) with the
platform CA and signs the intent with them. The naive executor deploys. -/
example : acceptsNaive cfg [10, 11, 12, 98, 97] [] 50 (order [⟨98, .intent intent0⟩, ⟨97, .intent intent0⟩]) = true := by decide

/-- The specified executor refuses the same work order. -/
example : accepts cfg [] 50 (order [⟨98, .intent intent0⟩, ⟨97, .intent intent0⟩]) = false := by decide

end Broker
