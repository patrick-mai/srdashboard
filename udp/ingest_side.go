package udp

func (p *Pipeline) ingestSide(msg Message, _ []byte, verbose bool) (bool, int) {
	if msg.MessageType == "Event" && msg.MessageVerb == "Trace" {
		p.ingestTraces(msg, verbose)
		return true, 0
	}
	return false, 0
}
