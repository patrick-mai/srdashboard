# Event/Lane UDP (receive)

The dashboard accepts optional `Event` / `Lane` datagrams on the same UDP port as shots (default 5000). A Lane update can put shooter name, club, discipline and warmup flag on a stand **before** the first shot.

Who sends Lane is up to the operator:

- **meyton-poll** builds Lane from the Shootmaster database.
- A separate private helper can build Lane from OpticScore’s range assignment feed when the operator’s DISAG licence allows it. That helper is **not** part of this tree.

Receiving Lane is part of the public dashboard. Producing Lane from a private vendor API is not documented here.
