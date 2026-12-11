/-
The broker's security properties.

Threat model. The adversary controls TestifySec entirely: the control plane,
its databases and its signing keys, including the platform's Fulcio CA. It
writes every field of every work order. It cannot:

* sign with a key it does not hold (signatures are unforgeable), and it holds
  none of the customer's pinned policy roots or approver keys;
* change the executor's code or configuration, which the customer pinned in
  their own account (stack-pinned launch template, or an attested enclave
  measurement);
* read the executor's memory.

Under those assumptions the theorems below say TestifySec can neither cause a
credential use (`never_cause`, `adversary_cannot_cause`) nor learn anything
about a credential (`never_see`, `never_see_run`), and that each approved
intent is used at most once (`single_use`).
-/
import Broker.Model

namespace Broker

/-! ## Unpacking the decision -/

theorem accepts_spec (c : Config) (used : List Nonce) (now : Time) (w : WorkOrder) :
    accepts c used now w = true ↔
      policySigned c w = true ∧ intentApproved c w = true ∧ allowedByPolicy w = true ∧
      now ≤ w.intent.notAfter ∧ w.intent.nonce ∉ used := by
  simp [accepts, Bool.and_eq_true]
  constructor
  · intro ⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩; exact ⟨a, b, c, d, e⟩
  · intro ⟨a, b, c, d, e⟩; exact ⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩

/-- **Never cause.** If the executor uses the credential, every condition the
customer pinned held for that work order. -/
theorem never_cause (c : Config) (s : State) (w : WorkOrder) (n : Nonce) (t : Target) (x : Nat)
    (h : Event.useCred n t x ∈ (step c s w).2) :
    accepts c s.used s.now w = true ∧ n = w.intent.nonce ∧ t = w.intent.target := by
  unfold step at h
  split at h
  · rename_i hacc
    simp at h
    exact ⟨hacc, h.1, h.2.1⟩
  · simp at h

/-! ## The adversary -/

/-- A signature the adversary can present: either made with a key it holds,
or a genuine signature it observed (replay). -/
def Obtainable (adv : List Key) (genuine : List Sig) (s : Sig) : Prop :=
  s.key ∈ adv ∨ s ∈ genuine

theorem signers_mem {m : Msg} {allowed : List Key} {sigs : List Sig} {k : Key}
    (h : k ∈ signers m allowed sigs) :
    ∃ s ∈ sigs, s.key = k ∧ s.msg = m ∧ k ∈ allowed := by
  unfold signers at h
  have h' := (List.mem_eraseDups).1 h
  obtain ⟨s, hs, rfl⟩ := List.mem_map.1 h'
  have ⟨hs1, hs2⟩ := List.mem_filter.1 hs
  simp [Bool.and_eq_true] at hs2
  exact ⟨s, hs1, rfl, hs2.1, hs2.2⟩

/-- If none of the presented approvals can count, the intent is not approved. -/
theorem signers_nil_of {m : Msg} {allowed : List Key} {sigs : List Sig}
    (h : ∀ s ∈ sigs, s.msg = m → s.key ∉ allowed) :
    signers m allowed sigs = [] := by
  apply List.eq_nil_iff_forall_not_mem.2
  intro k hk
  obtain ⟨s, hs, rfl, hm, hka⟩ := signers_mem hk
  exact h s hs hm hka

/-- **The adversary cannot cause a credential use.** Suppose every approval
in the work order is one the adversary could obtain, it holds none of the
environment's approver keys, and no approver genuinely signed this intent.
Then the executor refuses, whatever else the adversary forged. In particular
holding the platform's CA key buys nothing, because the executor counts only
the approver keys the customer pinned. -/
theorem adversary_cannot_cause (c : Config) (s : State) (w : WorkOrder)
    (adv : List Key) (genuine : List Sig)
    (hobt : ∀ a ∈ w.approvals, Obtainable adv genuine a)
    (hkeys : ∀ k ∈ adv, k ∉ c.approvers w.intent.env)
    (hgen : ∀ g ∈ genuine, g.msg = .intent w.intent → g.key ∉ c.approvers w.intent.env) :
    accepts c s.used s.now w = false := by
  have hnil : signers (.intent w.intent) (c.approvers w.intent.env) w.approvals = [] := by
    apply signers_nil_of
    intro a ha hm
    rcases hobt a ha with hk | hg
    · exact hkeys _ hk
    · exact hgen a hg hm
  have : intentApproved c w = false := by
    simp [intentApproved, hnil]
    omega
  simp [accepts, this]

/-- No use at all: the step's events contain no credential use. -/
theorem adversary_no_use (c : Config) (s : State) (w : WorkOrder)
    (adv : List Key) (genuine : List Sig)
    (hobt : ∀ a ∈ w.approvals, Obtainable adv genuine a)
    (hkeys : ∀ k ∈ adv, k ∉ c.approvers w.intent.env)
    (hgen : ∀ g ∈ genuine, g.msg = .intent w.intent → g.key ∉ c.approvers w.intent.env)
    (n : Nonce) (t : Target) (x : Nat) :
    Event.useCred n t x ∉ (step c s w).2 := by
  intro h
  have := (never_cause c s w n t x h).1
  rw [adversary_cannot_cause c s w adv genuine hobt hkeys hgen] at this
  cases this

/-! ## Never see -/

/-- **Never see**, for one step: what the control plane observes does not
depend on the credential, and neither does the executor's next state apart
from the credential itself. -/
theorem never_see (c : Config) (s : State) (w : WorkOrder) (x y : Nat) :
    controlView (step c { s with secret := x } w).2 = controlView (step c { s with secret := y } w).2 ∧
    (step c { s with secret := x } w).1.used = (step c { s with secret := y } w).1.used := by
  unfold step
  by_cases h : accepts c s.used s.now w = true
  · simp [h, controlView]
  · simp [h]

/-- **Never see**, for any run: two runs whose credentials are minted
differently show the control plane exactly the same reports. -/
theorem never_see_run (c : Config) (m1 m2 : Nat → Nat) (ws : List WorkOrder) :
    ∀ s1 s2 : State, s1.used = s2.used → s1.now = s2.now →
      controlView (run c m1 s1 ws).2 = controlView (run c m2 s2 ws).2 ∧
      (run c m1 s1 ws).1.used = (run c m2 s2 ws).1.used := by
  induction ws with
  | nil => intro s1 s2 hu _; simp [run, controlView, hu]
  | cons w ws ih =>
    intro s1 s2 hu hn
    simp only [run]
    have hacc : accepts c s1.used s1.now w = accepts c s2.used s2.now w := by rw [hu, hn]
    unfold step
    simp only [hacc]
    split
    · have := ih { s1 with secret := m1 s1.used.length, used := w.intent.nonce :: s1.used }
                  { s2 with secret := m2 s2.used.length, used := w.intent.nonce :: s2.used }
                  (by simp [hu]) (by simp [hn])
      simp [controlView, this.1, this.2]
    · have := ih { s1 with secret := m1 s1.used.length } { s2 with secret := m2 s2.used.length }
                  (by simp [hu]) (by simp [hn])
      simp [controlView, this.1, this.2]

/-! ## Single use -/

theorem uses_append (n : Nonce) (a b : List Event) : uses n (a ++ b) = uses n a + uses n b := by
  induction a with
  | nil => simp [uses]
  | cons e es ih =>
    cases e with
    | useCred m t x => simp [uses, ih, Nat.add_assoc]
    | report r => simp [uses, ih]

theorem run_used_mono (c : Config) (mint : Nat → Nat) (ws : List WorkOrder) :
    ∀ s : State, ∀ n, n ∈ s.used → n ∈ (run c mint s ws).1.used := by
  induction ws with
  | nil => intro s n h; simpa [run] using h
  | cons w ws ih =>
    intro s n h
    simp only [run]
    unfold step
    split
    · exact ih _ n (by simp [h])
    · exact ih _ n (by simpa using h)

/-- **Single use.** Across any run, the credential is used at most once per
intent nonce, and never for a nonce the executor had already used. -/
theorem single_use (c : Config) (mint : Nat → Nat) (n : Nonce) (ws : List WorkOrder) :
    ∀ s : State, (n ∈ s.used → uses n (run c mint s ws).2 = 0) ∧ uses n (run c mint s ws).2 ≤ 1 := by
  induction ws with
  | nil => intro s; simp [run, uses]
  | cons w ws ih =>
    intro s
    simp only [run, uses_append]
    unfold step
    split
    · rename_i hacc
      have hfresh : w.intent.nonce ∉ s.used := ((accepts_spec _ _ _ _).1 (by simpa using hacc)).2.2.2.2
      have ihs := ih { s with secret := mint s.used.length, used := w.intent.nonce :: s.used }
      by_cases hn : w.intent.nonce = n
      · subst hn
        have h0 := ihs.1 (by simp)
        refine ⟨fun h => absurd h hfresh, ?_⟩
        simp [uses, h0]
      · have hu : uses n [Event.useCred w.intent.nonce w.intent.target (mint s.used.length),
                            Event.report ⟨w.intent.nonce, true⟩] = 0 := by simp [uses, hn]
        refine ⟨fun h => ?_, ?_⟩
        · rw [hu, ihs.1 (by simp [h])]
        · rw [hu]; simpa using ihs.2
    · have ihs := ih { s with secret := mint s.used.length }
      refine ⟨fun h => ?_, ?_⟩
      · simp [uses, ihs.1 (by simpa using h)]
      · simpa [uses] using ihs.2

end Broker
