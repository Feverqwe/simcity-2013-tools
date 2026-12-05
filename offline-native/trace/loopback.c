/* Compile as a freestanding Windows x86 DLL. All OS calls are supplied
 * by the diagnostic host so it can validate the original Winsock slots. */
typedef unsigned char u8;
typedef unsigned short u16;
typedef unsigned int u32;
typedef int i32;
typedef unsigned int socket_t;
typedef void *handle;
#define WINAPI __stdcall
#define EXPORT __declspec(dllexport)
#define OUTBOUND 1
#define INBOUND 2
#define MAX_CAPTURE (64u * 1024u * 1024u)

typedef i32 (WINAPI *transfer)(socket_t, void *, i32, i32);

struct socket_address {
    u16 family;
    u16 port;
    u32 ipv4;
    u8 padding[8];
};

struct trace_api {
    transfer send;
    transfer recv;
    i32 (WINAPI *peer)(socket_t, struct socket_address *, i32 *);
    i32 (WINAPI *get_wsa_error)(void);
    void (WINAPI *set_wsa_error)(i32);
    handle (WINAPI *create_file)(const u16 *, u32, u32, void *, u32, u32, handle);
    i32 (WINAPI *write_file)(handle, const void *, u32, u32 *, void *);
    i32 (WINAPI *close_handle)(handle);
    u32 (WINAPI *tick_count)(void);
    void (WINAPI *sleep)(u32);
    i32 (WINAPI *protect)(void *, u32, u32, u32 *);
};

struct record {
    u32 tick;
    socket_t socket;
    u32 direction;
    u32 length;
};

static const struct trace_api *api;
static transfer *send_slot;
static transfer *recv_slot;
static handle trace;
static u16 port_network;
static u32 written;
static u32 lost;
static u32 busy;

static void lock_trace(void) {
    while (__atomic_exchange_n(&busy, 1, __ATOMIC_ACQUIRE)) api->sleep(0);
}

static void unlock_trace(void) {
    __atomic_store_n(&busy, 0, __ATOMIC_RELEASE);
}

static i32 write_exact(const void *buffer, u32 length) {
    u32 count = 0;
    return api->write_file(trace, buffer, length, &count, (void *)0) && count == length;
}

static void record_bytes(socket_t socket, u32 direction, const void *buffer, u32 length) {
    struct socket_address peer;
    i32 address_length = sizeof(peer);
    if (api->peer(socket, &peer, &address_length) != 0 ||
        address_length != sizeof(peer) || peer.family != 2 || peer.ipv4 != 0x0100007f ||
        peer.port != port_network) return;

    struct record header;
    header.tick = api->tick_count();
    header.socket = socket;
    header.direction = direction;
    header.length = length;

    lock_trace();
    if (trace) {
        if (lost || MAX_CAPTURE - written < sizeof(header) ||
            length > MAX_CAPTURE - written - sizeof(header) ||
            !write_exact(&header, sizeof(header)) || !write_exact(buffer, length)) {
            lost = 1;
        } else {
            written += sizeof(header) + length;
        }
    }
    unlock_trace();
}

static i32 WINAPI trace_send(socket_t socket, void *buffer, i32 length, i32 flags) {
    i32 count = api->send(socket, buffer, length, flags);
    i32 error = api->get_wsa_error();
    if (count > 0) record_bytes(socket, OUTBOUND, buffer, (u32)count);
    api->set_wsa_error(error);
    return count;
}

static i32 WINAPI trace_recv(socket_t socket, void *buffer, i32 length, i32 flags) {
    i32 count = api->recv(socket, buffer, length, flags);
    i32 error = api->get_wsa_error();
    if (count > 0) record_bytes(socket, INBOUND, buffer, (u32)count);
    api->set_wsa_error(error);
    return count;
}

static i32 replace_slots(transfer expected_send, transfer expected_recv, transfer send, transfer recv) {
    u32 send_protection, recv_protection, ignored;
    if (*send_slot != expected_send || *recv_slot != expected_recv) return 0;
    if (!api->protect(send_slot, sizeof(*send_slot), 4, &send_protection)) return 0;
    if (!api->protect(recv_slot, sizeof(*recv_slot), 4, &recv_protection)) {
        api->protect(send_slot, sizeof(*send_slot), send_protection, &ignored);
        return 0;
    }
    *send_slot = send;
    *recv_slot = recv;
    api->protect(recv_slot, sizeof(*recv_slot), recv_protection, &ignored);
    api->protect(send_slot, sizeof(*send_slot), send_protection, &ignored);
    return 1;
}

/* Install before the target starts using the slots. The API table and slot
 * addresses must outlive the capture. The path must be a new private file. */
EXPORT i32 WINAPI SimCityTraceStart(const struct trace_api *functions, const u16 *path,
                                  u32 port, transfer *send, transfer *recv) {
    static const char magic[] = "SC13SOCK";
    if (trace || !functions || !path || port == 0 || port > 65535 ||
        !send || !recv || send == recv || *send != functions->send || *recv != functions->recv) return 0;

    api = functions;
    send_slot = send;
    recv_slot = recv;
    port_network = (u16)((port >> 8) | (port << 8));
    written = sizeof(magic) - 1;
    lost = 0;
    trace = api->create_file(path, 0x40000000u, 0, (void *)0, 1, 0x80, (handle)0);
    if (trace == (handle)-1) {
        trace = (handle)0;
        return 0;
    }
    if (!write_exact(magic, written) || !replace_slots(api->send, api->recv, trace_send, trace_recv)) {
        api->close_handle(trace);
        trace = (handle)0;
        return 0;
    }
    return 1;
}

/* The host calls this after its socket workers have stopped. */
EXPORT i32 WINAPI SimCityTraceStop(void) {
    if (!trace || !replace_slots(trace_send, trace_recv, api->send, api->recv)) return -1;
    lock_trace();
    if (!api->close_handle(trace)) lost = 1;
    trace = (handle)0;
    i32 result = (i32)lost;
    unlock_trace();
    return result;
}
