// conn.blood's Windows part.
#include <winsock2.h>
#include <stdint.h>

// Windows limits no program's sockets by a number that could be raised.
void intra_many_descriptors(void) {}

/// The port of the caller at the other end, -1 when it is not on 127.0.0.1.
int intra_win_peer_port(uint64_t socket) {
    struct sockaddr_in it = {0};
    int size = sizeof it;
    if (getpeername((SOCKET)socket, (struct sockaddr *)&it, &size) || it.sin_family != AF_INET || it.sin_addr.s_addr != htonl(INADDR_LOOPBACK)) return -1;
    return ntohs(it.sin_port);
}
