package raft_robust

import (
	"fmt"

	"diasim/pkg/core"
	"diasim/pkg/outputs"
)

// ── Timer intervals ──────────────────────────────────────────────────────────

const (
	electionBaseInterval = 15
	electionJitter       = 2
	replicationInterval  = 5

	// ── MODIFICA DI ROBUSTEZZA ──────────────────────────────────────────────

	// termBoundMultiplier: moltiplicatore per il calcolo del term massimo
	// accettabile. In un sistema con n nodi e guasti solo crash-stop, il term
	// cresce al massimo di 1 per ogni round di elezione fallita. Con n nodi e
	// timeout sfalsati, il numero massimo di round prima della convergenza è
	// O(n). Un margine di 5× è abbondante per qualsiasi scenario legittimo.
	//
	// Difende da: byz_active con LOG_REQ(lTerm=999) — un singolo nodo
	// Byzantine non può più forzare tutti i follower ad aggiornare al term 999,
	// poiché il limite è n×5 = 155 per n=31.
	termBoundMultiplier = int64(5)

	// leaderLease: durata della "leader lease" in unità di tempo. Dopo aver ricevuto
	// un LOG_REQ valido dal leader corrente, un follower entra in un periodo
	// protetto durante il quale ignora richieste di cambio leader provenienti
	// da altri nodi.
	//
	// Ispirato alle leader lease di TiKV e CockroachDB, che usano lo stesso
	// principio per migliorare la resistenza in scenari avversi.
	//
	// Difende da: byz_leader con EquivocatingAdversary — N30 invia LOG_REQ
	// corrotti con lTerm=1 che tentano di destabilizzare il leader corretto.
	// Con la lease, il follower rimane fedele al leader legittimo per almeno
	// leaderLease unità di tempo dopo l'ultimo heartbeat valido.
	//
	// Costo: dopo un crash del leader, i follower attendono fino a
	// leaderLease unità di tempo aggiuntive prima di avviare una nuova
	// elezione. La lease era misurata in tick del timer di replica (15 tick
	// da replicationInterval = 5): 75 unità di tempo, non le 15 di
	// electionBaseInterval come diceva il commento originale. Il valore è
	// stato conservato.
	leaderLease = int64(15 * replicationInterval)
)

// ── Roles ────────────────────────────────────────────────────────────────────

type role string

const (
	roleFollower  role = "follower"
	roleCandidate role = "candidate"
	roleLeader    role = "leader"
)

// ── Message types ────────────────────────────────────────────────────────────

type msgKind string

const (
	kindVoteRequest  msgKind = "VOTE_REQ"
	kindVoteResponse msgKind = "VOTE_RESP"
	kindLogRequest   msgKind = "LOG_REQ"
	kindLogResponse  msgKind = "LOG_RESP"
	kindForward      msgKind = "FORWARD"
)

type Msg struct {
	Kind msgKind

	CandidateID core.NodeID
	CTerm       int64
	CLogLength  int
	CLogTerm    int64

	VoterID core.NodeID
	VTerm   int64
	Granted bool

	LeaderID     core.NodeID
	LTerm        int64
	PrefixLen    int
	PrefixTerm   int64
	LeaderCommit int
	Suffix       []LogEntry

	FollowerID core.NodeID
	FTerm      int64
	Ack        int
	Success    bool

	ForwardValue any
}

func (m Msg) String() string {
	switch m.Kind {
	case kindVoteRequest:
		return fmt.Sprintf("VoteReq(cand=%s,term=%d)", m.CandidateID, m.CTerm)
	case kindVoteResponse:
		return fmt.Sprintf("VoteResp(voter=%s,term=%d,ok=%v)", m.VoterID, m.VTerm, m.Granted)
	case kindLogRequest:
		return fmt.Sprintf("LogReq(leader=%s,term=%d,pfx=%d,sfx=%d)", m.LeaderID, m.LTerm, m.PrefixLen, len(m.Suffix))
	case kindLogResponse:
		return fmt.Sprintf("LogResp(follower=%s,term=%d,ack=%d,ok=%v)", m.FollowerID, m.FTerm, m.Ack, m.Success)
	case kindForward:
		return fmt.Sprintf("Forward(val=%v)", m.ForwardValue)
	default:
		return fmt.Sprintf("RaftMsg(%s)", m.Kind)
	}
}

type LogEntry struct {
	Term  int64
	Value any
}

// ── State keys ───────────────────────────────────────────────────────────────

var (
	sCurrentTerm = core.NewKey[int64]("raft_currentTerm")
	sVotedFor    = core.NewKey[core.NodeID]("raft_votedFor")
	sCurrentRole = core.NewKey[role]("raft_currentRole")
	// sCurrentLeader: l'ID del leader che il nodo riconosce nel term corrente.
	sCurrentLeader = core.NewKey[core.NodeID]("raft_currentLeader")
	sVotesReceived = core.NewKey[map[core.NodeID]bool]("raft_votesReceived")
	sLog           = core.NewKey[[]LogEntry]("raft_log")
	sCommitLength  = core.NewKey[int]("raft_commitLength")
	sSentLength    = core.NewKey[map[core.NodeID]int]("raft_sentLength")
	sAckedLength   = core.NewKey[map[core.NodeID]int]("raft_ackedLength")
	sNodeIndex     = core.NewKey[int]("raft_nodeIndex")
	sDelivered     = core.NewKey[[]any]("raft_delivered")
	sAllNodes      = core.NewKey[[]core.NodeID]("raft_allNodes")
	// FIX #3: sostituisce il flag booleano sValuesInjected con l'ID dell'ultimo
	// leader a cui l'initiator ha inoltrato i valori.
	//
	// PROBLEMA ORIGINALE: sValuesInjected era un flag booleano globale. Una volta
	// impostato a true (dopo il primo forward al leader L1), se L1 crashava o
	// veniva destabilizzato prima di committare, e un nuovo leader L2 veniva
	// eletto, l'initiator non rispediva i valori a L2. Il nuovo leader rimaneva
	// senza valori da replicare e la simulazione non terminava mai.
	//
	// FIX: teniamo traccia dell'ultimo leader a cui abbiamo fatto forward.
	// Ogni volta che il nodo initiator scopre un leader diverso, riinvia i
	// valori non ancora committati. La dedup in handleForward impedisce che
	// lo stesso valore venga aggiunto più volte al log.
	sLastKnownLeader = core.NewKey[core.NodeID]("raft_lastKnownLeader")
	// sLeaderLeaseAt: istante dell'ultimo LOG_REQ valido ricevuto dal
	// leader corrente. Usato per calcolare se la lease è ancora attiva.
	sLeaderLeaseAt = core.NewKey[int64]("raft_leaderLeaseAt")
)

// ── Timers ───────────────────────────────────────────────────────────────────

var (
	// election fires when a follower or candidate has heard from no leader
	// for its election timeout.
	election = core.NewTimer("election")
	// heartbeat fires every replicationInterval on the leader.
	heartbeat = core.NewTimer("heartbeat")
)

// ── Algorithm ────────────────────────────────────────────────────────────────

type Algorithm struct {
	Values    []any
	Initiator core.NodeID
}

func (a *Algorithm) OnStart(n *core.Node) {
	neighbors := n.Neighbors()
	allNodes := append([]core.NodeID{n.ID()}, neighbors...)

	nodeIndex := 0
	for _, nb := range neighbors {
		if nb < n.ID() {
			nodeIndex++
		}
	}

	sCurrentTerm.Set(n, 0)
	sVotedFor.Set(n, "")
	sCurrentRole.Set(n, roleFollower)
	sCurrentLeader.Set(n, "")
	sVotesReceived.Set(n, map[core.NodeID]bool{})
	sLog.Set(n, []LogEntry{})
	sCommitLength.Set(n, 0)
	sSentLength.Set(n, make(map[core.NodeID]int))
	sAckedLength.Set(n, make(map[core.NodeID]int))
	sNodeIndex.Set(n, nodeIndex)
	sDelivered.Set(n, []any{})
	sAllNodes.Set(n, allNodes)
	sLastKnownLeader.Set(n, "")                // FIX #3
	sLeaderLeaseAt.Set(n, n.Now()-leaderLease) // ROBUSTEZZA: nessuna lease attiva all'avvio

	election.Start(n, a.electionTimeout(n))
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	payload, ok := msg.Payload.(Msg)
	if !ok {
		return
	}

	switch payload.Kind {
	case kindVoteRequest:
		a.handleVoteRequest(n, payload)
	case kindVoteResponse:
		a.handleVoteResponse(n, payload)
	case kindLogRequest:
		a.handleLogRequest(n, payload)
	case kindLogResponse:
		a.handleLogResponse(n, payload)
	case kindForward:
		a.handleForward(n, payload)
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	if a.isDone(n) {
		heartbeat.Stop(n)
		election.Stop(n)
		n.RequestStop()
		return
	}

	switch {
	case heartbeat.Fired(n):
		for _, nb := range n.Neighbors() {
			a.replicateLog(n, nb)
		}
	case election.Fired(n):
		a.handleElectionTimeout(n)
	}
}

// ── Election timeout ─────────────────────────────────────────────────────────

func (a *Algorithm) handleElectionTimeout(n *core.Node) {
	currentRole := sCurrentRole.Get(n)
	if currentRole == roleLeader {
		a.resetElectionTimer(n)
		return
	}

	currentTerm := sCurrentTerm.Get(n)
	currentTerm++
	sCurrentTerm.Set(n, currentTerm)
	sCurrentRole.Set(n, roleCandidate)
	sVotedFor.Set(n, n.ID())
	sVotesReceived.Set(n, map[core.NodeID]bool{n.ID(): true})

	log := sLog.Get(n)
	lastTerm := int64(0)
	if len(log) > 0 {
		lastTerm = log[len(log)-1].Term
	}

	n.Broadcast(Msg{
		Kind:        kindVoteRequest,
		CandidateID: n.ID(),
		CTerm:       currentTerm,
		CLogLength:  len(log),
		CLogTerm:    lastTerm,
	})

	a.resetElectionTimer(n)
}

// ── VoteRequest ──────────────────────────────────────────────────────────────

func (a *Algorithm) handleVoteRequest(n *core.Node, msg Msg) {
	currentTerm := sCurrentTerm.Get(n)
	allNodes := sAllNodes.Get(n)

	// ROBUSTEZZA – Term bound (Modifica 1):
	// Un candidato Byzantine non può richiedere voti con un term impossibilmente
	// alto. Rifiutiamo qualsiasi VoteRequest con CTerm > n × termBoundMultiplier.
	if msg.CTerm > int64(len(allNodes))*termBoundMultiplier {
		return
	}

	if msg.CTerm > currentTerm {
		currentTerm = msg.CTerm
		sCurrentTerm.Set(n, currentTerm)
		sCurrentRole.Set(n, roleFollower)
		sVotedFor.Set(n, "")
		a.resetElectionTimer(n)
	}

	log := sLog.Get(n)
	lastTerm := int64(0)
	if len(log) > 0 {
		lastTerm = log[len(log)-1].Term
	}

	logOk := msg.CLogTerm > lastTerm ||
		(msg.CLogTerm == lastTerm && msg.CLogLength >= len(log))

	votedFor := sVotedFor.Get(n)
	granted := false
	if msg.CTerm == currentTerm && logOk && (votedFor == "" || votedFor == msg.CandidateID) {
		sVotedFor.Set(n, msg.CandidateID)
		granted = true
		a.resetElectionTimer(n)
	}

	n.Send(msg.CandidateID, Msg{
		Kind:    kindVoteResponse,
		VoterID: n.ID(),
		VTerm:   currentTerm,
		Granted: granted,
	})
}

// ── VoteResponse ─────────────────────────────────────────────────────────────

func (a *Algorithm) handleVoteResponse(n *core.Node, msg Msg) {
	currentTerm := sCurrentTerm.Get(n)
	currentRole := sCurrentRole.Get(n)

	if currentRole == roleCandidate && msg.VTerm == currentTerm && msg.Granted {
		votes := sVotesReceived.Get(n)
		votes[msg.VoterID] = true

		allNodes := sAllNodes.Get(n)
		majority := (len(allNodes) + 1) / 2
		if len(votes) >= majority {
			sCurrentRole.Set(n, roleLeader)
			becomeLeaderTimers(n)
			setLeader(n, n.ID())

			log := sLog.Get(n)
			sentLength := make(map[core.NodeID]int)
			ackedLength := make(map[core.NodeID]int)
			for _, nb := range n.Neighbors() {
				sentLength[nb] = len(log)
				ackedLength[nb] = 0
			}
			ackedLength[n.ID()] = len(log)
			sSentLength.Set(n, sentLength)
			sAckedLength.Set(n, ackedLength)

			a.injectValues(n)

			for _, nb := range n.Neighbors() {
				a.replicateLog(n, nb)
			}
		}
	} else if msg.VTerm > currentTerm {
		// ROBUSTEZZA – Term bound (Modifica 1): rifiuta term implausibilmente alti.
		allNodes := sAllNodes.Get(n)
		if msg.VTerm > int64(len(allNodes))*termBoundMultiplier {
			return
		}
		sCurrentTerm.Set(n, msg.VTerm)
		sCurrentRole.Set(n, roleFollower)
		sVotedFor.Set(n, "")
		a.resetElectionTimer(n)
	}
}

// ── Broadcast / Forward ──────────────────────────────────────────────────────

// FIX #4: handleForward aggiunge dedup prima di appendare al log.
//
// PROBLEMA ORIGINALE: se l'initiator inviava più volte gli stessi valori a
// un nuovo leader (a causa del FIX #3), il leader li aggiungeva al log più
// volte senza verifiche. Questo causava entry duplicate nel log replicato,
// portando a un numero di valori consegnati superiore a quello atteso e
// rompendo la verifica di correttezza (values_correct=0 su nodi che avevano
// committato ["v1","v1","v2","v2","v3","v3"] invece di ["v1","v2","v3"]).
func (a *Algorithm) handleForward(n *core.Node, msg Msg) {
	if sCurrentRole.Get(n) != roleLeader {
		return
	}
	// Dedup: controlla se il valore è già presente nel log.
	log := sLog.Get(n)
	for _, entry := range log {
		if entry.Value == msg.ForwardValue {
			return
		}
	}
	a.appendAndReplicate(n, msg.ForwardValue)
}

func (a *Algorithm) appendAndReplicate(n *core.Node, value any) {
	currentTerm := sCurrentTerm.Get(n)
	log := sLog.Get(n)
	log = append(log, LogEntry{Term: currentTerm, Value: value})
	sLog.Set(n, log)

	sAckedLength.Get(n)[n.ID()] = len(log)

	for _, nb := range n.Neighbors() {
		a.replicateLog(n, nb)
	}
}

// injectValues: chiamato quando l'initiator vince l'elezione e diventa leader.
// Aggiunge al log i valori non ancora presenti (dedup per evitare duplicati
// nel caso in cui l'initiator avesse già fatto forward in un term precedente).
func (a *Algorithm) injectValues(n *core.Node) {
	if n.ID() != a.Initiator {
		return
	}
	// Segna il leader corrente come noto, così handleLogRequest non rimanderà
	// i valori a sé stessi se l'initiator riceverà un proprio LOG_REQ.
	sLastKnownLeader.Set(n, n.ID())

	// Dedup: aggiungi solo i valori non ancora nel log.
	log := sLog.Get(n)
	existing := make(map[interface{}]bool, len(log))
	for _, entry := range log {
		existing[entry.Value] = true
	}
	for _, v := range a.Values {
		if !existing[v] {
			a.appendAndReplicate(n, v)
		}
	}
}

// ── ReplicateLog ─────────────────────────────────────────────────────────────

func (a *Algorithm) replicateLog(n *core.Node, followerID core.NodeID) {
	log := sLog.Get(n)
	sentLength := sSentLength.Get(n)
	prefixLen := sentLength[followerID]
	if prefixLen > len(log) {
		prefixLen = len(log)
	}

	suffix := make([]LogEntry, len(log)-prefixLen)
	copy(suffix, log[prefixLen:])

	prefixTerm := int64(0)
	if prefixLen > 0 {
		prefixTerm = log[prefixLen-1].Term
	}

	n.Send(followerID, Msg{
		Kind:         kindLogRequest,
		LeaderID:     n.ID(),
		LTerm:        sCurrentTerm.Get(n),
		PrefixLen:    prefixLen,
		PrefixTerm:   prefixTerm,
		LeaderCommit: sCommitLength.Get(n),
		Suffix:       suffix,
	})
}

// ── LogRequest ───────────────────────────────────────────────────────────────

// FIX #3 (parte follower): l'initiator riinvia i valori non committati ogni
// volta che scopre un leader diverso dall'ultimo a cui ha già fatto forward.
//
// ROBUSTEZZA – Modifica 1 (term bound) + Modifica 2 (leader lease):
// Due guardie indipendenti che difendono da classi di attacco diverse.
func (a *Algorithm) handleLogRequest(n *core.Node, msg Msg) {
	currentTerm := sCurrentTerm.Get(n)
	allNodes := sAllNodes.Get(n)

	// ROBUSTEZZA – Modifica 1: Term bound.
	// Rifiuta term implausibilmente alti che non possono provenire da un leader
	// legittimo. In un sistema con n nodi, il term cresce al più di 1 per ogni
	// round di elezione. Un termine > n × termBoundMultiplier è un segnale
	// quasi certo di comportamento Byzantine (es. LOG_REQ con lTerm=999).
	//
	// Impatto su crash-stop: nessuno. Nei nostri esperimenti i term osservati
	// non superano mai 5 in scenari di solo crash.
	if msg.LTerm > int64(len(allNodes))*termBoundMultiplier {
		return
	}

	if msg.LTerm > currentTerm {
		// ROBUSTEZZA – Modifica 2: Leader lease.
		// Se abbiamo un leader riconosciuto e la lease è ancora attiva
		// (abbiamo ricevuto un LOG_REQ valido di recente), non accettiamo
		// rivendicazioni di leadership da un nodo diverso, anche se con
		// term superiore. Questo protegge il leader corretto durante la
		// finestra temporale in cui il Byzantine tenta di destabilizzarlo.
		//
		// La lease scade dopo leaderLease unità di tempo senza heartbeat valido,
		// consentendo elezioni normali dopo un vero crash del leader.
		knownLeader := sCurrentLeader.Get(n)
		if knownLeader != "" && msg.LeaderID != knownLeader {
			if n.Now()-sLeaderLeaseAt.Get(n) < leaderLease {
				// Lease attiva: ignora il tentativo di destabilizzazione.
				// Non aggiorniamo il term, non resettiamo il timer.
				return
			}
		}
		currentTerm = msg.LTerm
		sCurrentTerm.Set(n, currentTerm)
		sVotedFor.Set(n, "")
		a.resetElectionTimer(n)
	}

	if msg.LTerm == currentTerm {
		sCurrentRole.Set(n, roleFollower)
		setLeader(n, msg.LeaderID)
		a.resetElectionTimer(n)

		// FIX #3: usa sLastKnownLeader invece del flag booleano sValuesInjected.
		// Se il nodo initiator rileva un cambio di leader, rispedisce i valori
		// non ancora committati. La dedup in handleForward impedisce duplicati.
		if n.ID() == a.Initiator {
			lastLeader := sLastKnownLeader.Get(n)
			if lastLeader != msg.LeaderID {
				sLastKnownLeader.Set(n, msg.LeaderID)
				commitLength := sCommitLength.Get(n)
				if commitLength < len(a.Values) {
					for _, v := range a.Values[commitLength:] {
						n.Send(msg.LeaderID, Msg{Kind: kindForward, ForwardValue: v})
					}
				}
			}
		}
	}

	log := sLog.Get(n)
	logOk := len(log) >= msg.PrefixLen &&
		(msg.PrefixLen == 0 || log[msg.PrefixLen-1].Term == msg.PrefixTerm)

	if msg.LTerm == currentTerm && logOk {
		a.appendEntries(n, msg.PrefixLen, msg.LeaderCommit, msg.Suffix)
		ack := msg.PrefixLen + len(msg.Suffix)

		// ROBUSTEZZA – Modifica 2: rinnovo della leader lease.
		// Aggiorniamo l'istante dell'ultima validazione solo quando il LOG_REQ
		// ha superato ENTRAMBE le verifiche: term corretto E log consistente.
		// Un messaggio con log inconsistente potrebbe venire da un Byzantine
		// che ha indovinato il term corrente; non deve rinnovare la lease.
		sLeaderLeaseAt.Set(n, n.Now())

		n.Send(msg.LeaderID, Msg{
			Kind:       kindLogResponse,
			FollowerID: n.ID(),
			FTerm:      currentTerm,
			Ack:        ack,
			Success:    true,
		})
	} else {
		n.Send(msg.LeaderID, Msg{
			Kind:       kindLogResponse,
			FollowerID: n.ID(),
			FTerm:      currentTerm,
			Ack:        0,
			Success:    false,
		})
	}
}

// ── AppendEntries ────────────────────────────────────────────────────────────

func (a *Algorithm) appendEntries(n *core.Node, prefixLen, leaderCommit int, suffix []LogEntry) {
	log := sLog.Get(n)

	if len(suffix) > 0 && len(log) > prefixLen {
		index := min(len(log), prefixLen+len(suffix)) - 1
		if log[index].Term != suffix[index-prefixLen].Term {
			log = log[:prefixLen]
		}
	}

	if prefixLen+len(suffix) > len(log) {
		for i := len(log) - prefixLen; i < len(suffix); i++ {
			log = append(log, suffix[i])
		}
	}
	sLog.Set(n, log)

	commitLength := sCommitLength.Get(n)
	if leaderCommit > commitLength {
		delivered := sDelivered.Get(n)
		for i := commitLength; i < leaderCommit && i < len(log); i++ {
			delivered = append(delivered, log[i].Value)
			outputs.Commit.Emit(n, log[i].Value)
		}
		sDelivered.Set(n, delivered)
		sCommitLength.Set(n, leaderCommit)
	}
}

// ── LogResponse ──────────────────────────────────────────────────────────────

func (a *Algorithm) handleLogResponse(n *core.Node, msg Msg) {
	currentTerm := sCurrentTerm.Get(n)

	if msg.FTerm == currentTerm && sCurrentRole.Get(n) == roleLeader {
		if msg.Success && msg.Ack >= sAckedLength.Get(n)[msg.FollowerID] {
			sSentLength.Get(n)[msg.FollowerID] = msg.Ack
			sAckedLength.Get(n)[msg.FollowerID] = msg.Ack
			a.commitLogEntries(n)
		} else if sSentLength.Get(n)[msg.FollowerID] > 0 {
			sSentLength.Get(n)[msg.FollowerID]--
			a.replicateLog(n, msg.FollowerID)
		}
	} else if msg.FTerm > currentTerm {
		// ROBUSTEZZA – Modifica 1: term bound anche nelle risposte.
		// Un follower Byzantine non può forzare il leader a dimettersi
		// tramite una LOG_RESP con term implausibilmente alto.
		allNodes := sAllNodes.Get(n)
		if msg.FTerm > int64(len(allNodes))*termBoundMultiplier {
			return
		}
		sCurrentTerm.Set(n, msg.FTerm)
		sCurrentRole.Set(n, roleFollower)
		sVotedFor.Set(n, "")
		a.resetElectionTimer(n)
	}
}

// ── CommitLogEntries ─────────────────────────────────────────────────────────

func (a *Algorithm) commitLogEntries(n *core.Node) {
	allNodes := sAllNodes.Get(n)
	majority := (len(allNodes) + 1) / 2
	ackedLength := sAckedLength.Get(n)
	commitLength := sCommitLength.Get(n)
	log := sLog.Get(n)
	currentTerm := sCurrentTerm.Get(n)

	readyMax := 0
	for i := commitLength + 1; i <= len(log); i++ {
		count := 0
		for _, id := range allNodes {
			if ackedLength[id] >= i {
				count++
			}
		}
		if count >= majority {
			readyMax = i
		}
	}

	if readyMax > 0 && log[readyMax-1].Term == currentTerm {
		delivered := sDelivered.Get(n)
		for i := commitLength; i < readyMax; i++ {
			delivered = append(delivered, log[i].Value)
			outputs.Commit.Emit(n, log[i].Value)
		}
		sDelivered.Set(n, delivered)
		sCommitLength.Set(n, readyMax)

		for _, nb := range n.Neighbors() {
			a.replicateLog(n, nb)
		}
	}
}

func (a *Algorithm) isDone(n *core.Node) bool {
	delivered := sDelivered.Get(n)
	return len(delivered) >= len(a.Values) && len(a.Values) > 0
}

// setLeader records the leader the node recognises, and outputs it when it
// changes.
func setLeader(n *core.Node, id core.NodeID) {
	if sCurrentLeader.Get(n) != id {
		outputs.Leader.Emit(n, id)
	}
	sCurrentLeader.Set(n, id)
}

// ── Timer helpers ────────────────────────────────────────────────────────────

// electionTimeout staggers the timeouts by node index, so that one node
// usually times out first and wins the election.
func (a *Algorithm) electionTimeout(n *core.Node) int64 {
	return electionBaseInterval + replicationInterval*int64(sNodeIndex.Get(n))
}

// resetElectionTimer restarts the election timeout of a follower or a
// candidate, and stops the heartbeat of a leader that has just stepped down.
func (a *Algorithm) resetElectionTimer(n *core.Node) {
	if sCurrentRole.Get(n) == roleLeader {
		return
	}
	heartbeat.Stop(n)
	election.Start(n, a.electionTimeout(n))
}

// becomeLeaderTimers: a leader has no election timeout and sends a
// heartbeat (log replication) every replicationInterval.
func becomeLeaderTimers(n *core.Node) {
	election.Stop(n)
	heartbeat.Every(n, replicationInterval)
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
		if !sim.Inspect(id).Exists() || sim.IsCrashed(id) {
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

// CurrentLeader returns the leader node id currently believes in ("" if none).
func CurrentLeader(sim *core.Simulator, id core.NodeID) core.NodeID {
	return sCurrentLeader.Get(sim.Inspect(id))
}

func HasLeader(sim *core.Simulator, ids []core.NodeID) bool {
	for _, id := range ids {
		view := sim.Inspect(id)
		if !view.Exists() || sim.IsCrashed(id) {
			continue
		}
		if sCurrentRole.Get(view) == roleLeader {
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
		if sCurrentRole.Get(view) == roleLeader {
			return id
		}
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
