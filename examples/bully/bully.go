package bully

import (
	"fmt"
	"strconv"
	"strings"

	"diasim/pkg/core"
	"diasim/pkg/outputs"
)

// ── Timer intervals ──────────────────────────────────────────────────────────

// Durate in unità di tempo. La versione originale contava i tick di un
// timer da 3 unità: l'heartbeat partiva a ogni tick (la costante
// heartbeatInterval = 5 non era usata) e i timeout, scritti 20 e 10, erano
// in tick e scattavano dopo 21 e 11 tick. I valori qui sotto conservano
// quelle durate.
const (
	heartbeatInterval   = 3
	electionTimeout     = 63 // nessuna notizia dal leader
	electionWaitTimeout = 33 // attesa di ANSWER, o di COORDINATOR dopo un ANSWER
)

// ── Timers ───────────────────────────────────────────────────────────────────

var (
	// heartbeat: periodico sul leader (HEARTBEAT e REPLICATE).
	heartbeat = core.NewTimer("heartbeat")
	// leaderTimeout: un follower non ha notizie dal leader da electionTimeout.
	leaderTimeout = core.NewTimer("leaderTimeout")
	// electionWait: un candidato attende ANSWER o COORDINATOR.
	electionWait = core.NewTimer("electionWait")
)

// ── Message types ────────────────────────────────────────────────────────────

type msgKind string

const (
	kindElection    msgKind = "ELECTION"
	kindAnswer      msgKind = "ANSWER"
	kindCoordinator msgKind = "COORDINATOR"
	kindHeartbeat   msgKind = "HEARTBEAT"
	kindReplicate   msgKind = "REPLICATE"
	kindAck         msgKind = "ACK"
	kindForward     msgKind = "FORWARD"
)

// Msg is the payload for all bully messages.
type Msg struct {
	Kind     msgKind
	From     core.NodeID
	Priority int
	Value    any
	Values   []any // log completo inviato dal leader
	Index    int   // value index for ACK
	// FIX #2: il leader comunica il proprio commit index ai follower,
	// così i follower consegnano solo valori effettivamente committati.
	LeaderCommit int
}

func (m Msg) String() string {
	switch m.Kind {
	case kindElection:
		return fmt.Sprintf("ELECTION(from=%s,pri=%d)", m.From, m.Priority)
	case kindAnswer:
		return fmt.Sprintf("ANSWER(from=%s,pri=%d)", m.From, m.Priority)
	case kindCoordinator:
		return fmt.Sprintf("COORDINATOR(from=%s,pri=%d)", m.From, m.Priority)
	case kindHeartbeat:
		return fmt.Sprintf("HEARTBEAT(leader=%s)", m.From)
	case kindReplicate:
		return fmt.Sprintf("REPLICATE(leader=%s,vals=%d,commit=%d)", m.From, len(m.Values), m.LeaderCommit)
	case kindAck:
		return fmt.Sprintf("ACK(from=%s,idx=%d)", m.From, m.Index)
	case kindForward:
		return fmt.Sprintf("FORWARD(val=%v)", m.Value)
	default:
		return fmt.Sprintf("BullyMsg(%s)", m.Kind)
	}
}

// ── State keys ───────────────────────────────────────────────────────────────

var (
	sPriority       = core.NewKey[int]("bully_priority")
	sLeaderID       = core.NewKey[core.NodeID]("bully_leaderID")
	sLeaderPriority = core.NewKey[int]("bully_leaderPri")
	sElecting       = core.NewKey[bool]("bully_electing")
	sGotAnswer      = core.NewKey[bool]("bully_gotAnswer")
	sAllNodes       = core.NewKey[[]core.NodeID]("bully_allNodes")
	sDelivered      = core.NewKey[[]any]("bully_delivered")
	sValuesInjected = core.NewKey[bool]("bully_valuesInjected")
	sPendingValues  = core.NewKey[[]any]("bully_pendingValues")
	sReplicatedVals = core.NewKey[[]any]("bully_replicatedVals")
	sAckCounts      = core.NewKeyWith("bully_ackCounts", func() map[int]map[core.NodeID]bool {
		return make(map[int]map[core.NodeID]bool)
	})
	sCommitIndex = core.NewKey[int]("bully_commitIndex")
	sIsLeader    = core.NewKey[bool]("bully_isLeader")
	// FIX #2: log locale del follower, separato da sDelivered.
	// sDelivered contiene solo i valori che il leader ha committato (LeaderCommit),
	// sLocalLog contiene tutti i valori ricevuti (non-committati inclusi).
	sLocalLog = core.NewKey[[]any]("bully_localLog")
)

// ── Algorithm ────────────────────────────────────────────────────────────────

type Algorithm struct {
	Values    []any
	Initiator core.NodeID
}

func priority(id core.NodeID) int {
	s := string(id)
	s = strings.TrimLeft(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_")
	p, _ := strconv.Atoi(s)
	return p
}

func (a *Algorithm) OnStart(n *core.Node) {
	allNodes := append([]core.NodeID{n.ID()}, n.Neighbors()...)
	pri := priority(n.ID())

	sPriority.Set(n, pri)
	sLeaderID.Set(n, "")
	sLeaderPriority.Set(n, -1)
	sElecting.Set(n, false)
	sGotAnswer.Set(n, false)
	sAllNodes.Set(n, allNodes)
	sDelivered.Set(n, []any{})
	sLocalLog.Set(n, []any{}) // FIX #2
	sValuesInjected.Set(n, false)
	sPendingValues.Set(n, []any{})
	sReplicatedVals.Set(n, []any{})
	sAckCounts.Set(n, make(map[int]map[core.NodeID]bool))
	sCommitIndex.Set(n, 0)
	sIsLeader.Set(n, false)

	a.startElection(n)
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	payload, ok := msg.Payload.(Msg)
	if !ok {
		return
	}

	switch payload.Kind {
	case kindElection:
		a.handleElection(n, payload)
	case kindAnswer:
		a.handleAnswer(n, payload)
	case kindCoordinator:
		a.handleCoordinator(n, payload)
	case kindHeartbeat:
		a.handleHeartbeat(n, payload)
	case kindReplicate:
		a.handleReplicate(n, payload)
	case kindAck:
		a.handleAck(n, payload)
	case kindForward:
		a.handleForward(n, payload)
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	if a.isDone(n) {
		heartbeat.Stop(n)
		leaderTimeout.Stop(n)
		electionWait.Stop(n)
		n.RequestStop()
		return
	}

	switch {
	case heartbeat.Fired(n):
		a.leaderTick(n)
	case electionWait.Fired(n):
		// Nessun COORDINATOR: se un nodo superiore ha risposto ma non si è
		// proclamato, si ricomincia; se nessuno ha risposto, si vince.
		if sGotAnswer.Get(n) {
			a.startElection(n)
		} else {
			a.becomeLeader(n)
		}
	case leaderTimeout.Fired(n):
		a.startElection(n)
	}
}

// heardFromLeader riarma il timeout di un follower che ha ricevuto notizie
// dal leader, e chiude un'eventuale elezione in corso.
func heardFromLeader(n *core.Node) {
	electionWait.Stop(n)
	leaderTimeout.Start(n, electionTimeout)
}

// ── Election logic ───────────────────────────────────────────────────────────

func (a *Algorithm) startElection(n *core.Node) {
	pri := sPriority.Get(n)

	sElecting.Set(n, true)
	sGotAnswer.Set(n, false)
	leaderTimeout.Stop(n)
	electionWait.Start(n, electionWaitTimeout)

	hasHigher := false
	for _, nb := range n.Neighbors() {
		if priority(nb) > pri {
			n.Send(nb, Msg{Kind: kindElection, From: n.ID(), Priority: pri})
			hasHigher = true
		}
	}

	if !hasHigher {
		a.becomeLeader(n)
	}
}

// FIX #1 – handleElection non deve innescare startElection se il nodo è già
// leader (sIsLeader=true) oppure conosce già un leader valido (sLeaderID != "").
//
// PROBLEMA ORIGINALE: quando il leader N30 riceveva messaggi ELECTION dai nodi
// a priorità inferiore (che li inviavano prima di ricevere il COORDINATOR),
// chiamava startElection → becomeLeader e rispediva COORDINATOR a tutti i 30
// nodi. Ciascuno di quei nodi, ricevendo il COORDINATOR, resettava sElecting=false;
// poi, alla ricezione del prossimo ELECTION da un nodo ancora inferiore, chiamava
// a sua volta startElection, inviando un nuovo ELECTION a N30, che lo gestiva
// con un altro becomeLeader... Il risultato era una cascata esponenziale di
// COORDINATOR che impediva alla simulazione di terminare entro i 50.000 step.
func (a *Algorithm) handleElection(n *core.Node, msg Msg) {
	pri := sPriority.Get(n)

	if pri > msg.Priority {
		// Rispondi sempre: il mittente deve sapere che esiste un nodo vivo
		// con priorità superiore.
		n.Send(msg.From, Msg{Kind: kindAnswer, From: n.ID(), Priority: pri})

		// Avvia una nuova elezione solo se:
		//   1. non siamo già in fase di elezione,
		//   2. non siamo già il leader,
		//   3. non conosciamo ancora un leader (leader ID vuoto).
		// Senza queste guardie il leader (o qualsiasi nodo che conosce già
		// il leader) innescava elezioni superflue a ogni ELECTION ricevuto,
		// creando la cascata descritta sopra.
		knownLeader := sLeaderID.Get(n)
		if !sElecting.Get(n) && !sIsLeader.Get(n) && knownLeader == "" {
			a.startElection(n)
		}
	}
}

func (a *Algorithm) handleAnswer(n *core.Node, msg Msg) {
	sGotAnswer.Set(n, true)
}

func (a *Algorithm) handleCoordinator(n *core.Node, msg Msg) {
	setLeader(n, msg.From)
	sLeaderPriority.Set(n, msg.Priority)
	sElecting.Set(n, false)
	sGotAnswer.Set(n, false)
	sIsLeader.Set(n, false)
	heartbeat.Stop(n)
	heardFromLeader(n)

	if n.ID() == a.Initiator && len(a.Values) > 0 {
		delivered := sDelivered.Get(n)
		if len(delivered) < len(a.Values) {
			for _, v := range a.Values[len(delivered):] {
				n.Send(msg.From, Msg{Kind: kindForward, From: n.ID(), Value: v})
			}
			sValuesInjected.Set(n, true)
		}
	}
}

func (a *Algorithm) becomeLeader(n *core.Node) {
	pri := sPriority.Get(n)

	sIsLeader.Set(n, true)
	sElecting.Set(n, false)
	sGotAnswer.Set(n, false)
	electionWait.Stop(n)
	leaderTimeout.Stop(n)
	heartbeat.Every(n, heartbeatInterval)
	setLeader(n, n.ID())
	sLeaderPriority.Set(n, pri)

	n.Broadcast(Msg{Kind: kindCoordinator, From: n.ID(), Priority: pri})

	if n.ID() == a.Initiator && len(a.Values) > 0 {
		delivered := sDelivered.Get(n)
		if len(delivered) < len(a.Values) {
			pending := sPendingValues.Get(n)
			for _, v := range a.Values[len(delivered):] {
				pending = append(pending, v)
			}
			sPendingValues.Set(n, pending)
			sValuesInjected.Set(n, true)
		}
	}
}

// ── Leader logic ─────────────────────────────────────────────────────────────

// FIX #2 (parte leader): il leader include il proprio commitIndex nel messaggio
// REPLICATE in modo che i follower sappiano fino a quale indice i valori sono
// stati confermati dalla maggioranza e possano consegnarli in sicurezza.
func (a *Algorithm) leaderTick(n *core.Node) {
	n.Broadcast(Msg{Kind: kindHeartbeat, From: n.ID()})

	pending := sPendingValues.Get(n)
	replicated := sReplicatedVals.Get(n)
	commitIdx := sCommitIndex.Get(n)

	if len(pending) > len(replicated) {
		newVals := pending[len(replicated):]
		replicated = append(replicated, newVals...)
		sReplicatedVals.Set(n, replicated)

		n.Broadcast(Msg{
			Kind:         kindReplicate,
			From:         n.ID(),
			Values:       replicated,
			LeaderCommit: commitIdx, // FIX #2
		})
	} else if len(replicated) > 0 && commitIdx < len(replicated) {
		// Re-replica finché non abbiamo il commit completo; include sempre
		// il commitIndex corrente così i follower si aggiornano.
		n.Broadcast(Msg{
			Kind:         kindReplicate,
			From:         n.ID(),
			Values:       replicated,
			LeaderCommit: commitIdx, // FIX #2
		})
	}
}

func (a *Algorithm) handleForward(n *core.Node, msg Msg) {
	if !sIsLeader.Get(n) {
		return
	}
	pending := sPendingValues.Get(n)
	replicated := sReplicatedVals.Get(n)
	for _, existing := range pending {
		if existing == msg.Value {
			return
		}
	}
	for _, existing := range replicated {
		if existing == msg.Value {
			return
		}
	}
	pending = append(pending, msg.Value)
	sPendingValues.Set(n, pending)
}

func (a *Algorithm) handleAck(n *core.Node, msg Msg) {
	if !sIsLeader.Get(n) {
		return
	}

	ackCounts := sAckCounts.Get(n)
	if ackCounts[msg.Index] == nil {
		ackCounts[msg.Index] = make(map[core.NodeID]bool)
	}
	ackCounts[msg.Index][msg.From] = true
	sAckCounts.Set(n, ackCounts)

	allNodes := sAllNodes.Get(n)
	majority := len(allNodes)/2 + 1
	commitIdx := sCommitIndex.Get(n)
	replicated := sReplicatedVals.Get(n)

	for i := commitIdx; i < len(replicated); i++ {
		count := len(ackCounts[i]) + 1
		if count >= majority {
			commitIdx = i + 1
		} else {
			break
		}
	}

	if commitIdx > sCommitIndex.Get(n) {
		sCommitIndex.Set(n, commitIdx)
		delivered := sDelivered.Get(n)
		for i := len(delivered); i < commitIdx; i++ {
			delivered = append(delivered, replicated[i])
			outputs.Commit.Emit(n, replicated[i])
		}
		sDelivered.Set(n, delivered)

		// FIX #2b – notifica immediata ai follower del nuovo commit index.
		//
		// PROBLEMA: il leader aggiorna sDelivered qui (in OnMessage), rendendo
		// isDone()=true. Il successivo OnTick ritorna subito senza chiamare
		// leaderTick, quindi nessun REPLICATE con LeaderCommit aggiornato viene
		// mai inviato. I follower restano in attesa di LeaderCommit > 0 per
		// sempre, e la simulazione non termina mai.
		//
		// FIX: broadcast immediato con il commitIdx appena raggiunto, senza
		// aspettare il prossimo tick. Questo garantisce che i follower ricevano
		// la notifica di commit anche quando il leader si ferma subito dopo.
		n.Broadcast(Msg{
			Kind:         kindReplicate,
			From:         n.ID(),
			Values:       replicated,
			LeaderCommit: commitIdx,
		})
	}
}

// ── Follower logic ───────────────────────────────────────────────────────────

func (a *Algorithm) handleHeartbeat(n *core.Node, msg Msg) {
	if !sIsLeader.Get(n) && !sElecting.Get(n) {
		leaderTimeout.Start(n, electionTimeout)
	}

	currentLeader := sLeaderID.Get(n)
	if currentLeader == "" || currentLeader == msg.From {
		setLeader(n, msg.From)
		sElecting.Set(n, false)
		heardFromLeader(n)
	}
}

// FIX #2 (parte follower): i follower mantengono un log locale (sLocalLog)
// separato dai valori consegnati (sDelivered).
//
// PROBLEMA ORIGINALE: i follower aggiungevano ogni valore ricevuto direttamente
// a sDelivered prima che il leader raggiungesse la maggioranza. Questo viola
// la safety: se il leader crashava dopo aver replicato a meno della maggioranza,
// nodi diversi avrebbero potuto consegnare valori diversi. Il sintomo visibile
// era values_committed > 0 anche quando f ≥ 16 (impossibile raggiungere la
// maggioranza), dando l'impressione erronea di successo parziale.
//
// FIX: il follower:
//  1. Aggiunge i nuovi valori a sLocalLog e manda ACK (per permettere al
//     leader di calcolare la maggioranza).
//  2. Consegna (sDelivered) solo fino a msg.LeaderCommit, che rappresenta
//     l'indice fino al quale il leader ha ricevuto la maggioranza degli ACK.
func (a *Algorithm) handleReplicate(n *core.Node, msg Msg) {
	setLeader(n, msg.From)
	sElecting.Set(n, false)
	if !sIsLeader.Get(n) {
		heardFromLeader(n)
	}

	// 1. Aggiorna il log locale e manda ACK per ogni nuova entry.
	localLog := sLocalLog.Get(n)
	for i := len(localLog); i < len(msg.Values); i++ {
		localLog = append(localLog, msg.Values[i])
		n.Send(msg.From, Msg{Kind: kindAck, From: n.ID(), Index: i})
	}
	sLocalLog.Set(n, localLog)

	// 2. Consegna solo i valori che il leader ha già committato.
	delivered := sDelivered.Get(n)
	for i := len(delivered); i < msg.LeaderCommit && i < len(localLog); i++ {
		delivered = append(delivered, localLog[i])
		outputs.Commit.Emit(n, localLog[i])
	}
	sDelivered.Set(n, delivered)
}

// setLeader records the leader the node recognises, and outputs it when it
// changes.
func setLeader(n *core.Node, id core.NodeID) {
	if sLeaderID.Get(n) != id {
		outputs.Leader.Emit(n, id)
	}
	sLeaderID.Set(n, id)
}

// ── Termination ──────────────────────────────────────────────────────────────

func (a *Algorithm) isDone(n *core.Node) bool {
	if len(a.Values) == 0 {
		return sLeaderID.Get(n) != ""
	}
	delivered := sDelivered.Get(n)
	return len(delivered) >= len(a.Values)
}

// ── Verification helpers ─────────────────────────────────────────────────────

func Committed(sim *core.Simulator, id core.NodeID) []any {
	view := sim.Inspect(id)
	if !view.Exists() {
		return nil
	}
	return sDelivered.Get(view)
}

func AllCommitted(sim *core.Simulator, ids []core.NodeID, expected []any) bool {
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		committed := Committed(sim, id)
		if len(committed) != len(expected) {
			return false
		}
		for i, v := range expected {
			if committed[i] != v {
				return false
			}
		}
	}
	return true
}

func HasLeader(sim *core.Simulator, ids []core.NodeID) bool {
	for _, id := range ids {
		view := sim.Inspect(id)
		if !view.Exists() || sim.IsCrashed(id) {
			continue
		}
		if sIsLeader.Get(view) {
			return true
		}
	}
	return false
}

func LeaderID(sim *core.Simulator, ids []core.NodeID) core.NodeID {
	for _, id := range ids {
		view := sim.Inspect(id)
		if !view.Exists() || sim.IsCrashed(id) {
			continue
		}
		if sIsLeader.Get(view) {
			return id
		}
	}
	return ""
}

func AgreedLeader(sim *core.Simulator, ids []core.NodeID) (core.NodeID, int, int) {
	votes := make(map[core.NodeID]int)
	total := 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		total++
		leader := sLeaderID.Get(sim.Inspect(id))
		if leader != "" {
			votes[leader]++
		}
	}
	bestLeader := core.NodeID("")
	bestCount := 0
	for l, c := range votes {
		// Ties go to the smallest ID, independently of map iteration order.
		if c > bestCount || (c == bestCount && l < bestLeader) {
			bestLeader = l
			bestCount = c
		}
	}
	return bestLeader, bestCount, total
}

func CountCorrectDeliveries(sim *core.Simulator, ids []core.NodeID, expected []any) (delivered, total int) {
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		total++
		committed := Committed(sim, id)
		if len(committed) >= len(expected) {
			match := true
			for i, v := range expected {
				if committed[i] != v {
					match = false
					break
				}
			}
			if match {
				delivered++
			}
		}
	}
	return
}
