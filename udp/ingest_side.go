package udp

func (p *Pipeline) ingestSide(_ Message, _ []byte, _ bool) (bool, int) {
	return false, 0
}