#pragma once

#include <cstdint>
#include <cstring>
#include <iostream>
#include <string>
#include <utility>
#include <vector>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

namespace trogon {
using Bytes = std::vector<std::uint8_t>;
inline constexpr std::size_t maxPayload = 1 << 20;

struct Reply {
    bool rejected;
    Bytes data;

    static Reply ok(Bytes data) { return {false, std::move(data)}; }
    static Reply error(const std::string& message) {
        return {true, Bytes(message.begin(), message.end())};
    }
};

inline std::uint32_t read32(const unsigned char* p) {
    std::uint32_t value = 0;
    for (int i = 0; i < 4; ++i) value |= std::uint32_t(p[i]) << (8 * i);
    return value;
}

inline void write32(unsigned char* p, std::uint32_t value) {
    for (int i = 0; i < 4; ++i) p[i] = static_cast<unsigned char>(value >> (8 * i));
}

// Handle one request at a time. stdout belongs exclusively to the protocol.
template <typename Handler>
int serve(Handler handle) {
#ifdef _WIN32
    if (_setmode(_fileno(stdin), _O_BINARY) == -1 ||
        _setmode(_fileno(stdout), _O_BINARY) == -1) return 1;
#endif
    unsigned char h[16];
    bool started = false;
    for (;;) {
        if (!std::cin.read(reinterpret_cast<char*>(h), 16) ||
            std::memcmp(h, "TGP1", 4) != 0) return 1;
        const auto op = read32(h + 8), size = read32(h + 12);
        if (size > maxPayload || (op < 2 && size != 0) || (op == 0) == started) return 1;
        Bytes body(size);
        if (size && !std::cin.read(reinterpret_cast<char*>(body.data()), size)) return 1;
        auto reply = op < 2 ? Reply::ok({}) : handle(op, body);
        if (reply.data.size() > maxPayload) return 1;
        write32(h + 8, reply.rejected ? 1 : 0);
        write32(h + 12, static_cast<std::uint32_t>(reply.data.size()));
        std::cout.write(reinterpret_cast<char*>(h), 16);
        if (!reply.data.empty()) {
            std::cout.write(reinterpret_cast<const char*>(reply.data.data()), reply.data.size());
        }
        if (!std::cout.flush()) return 1;
        if (op == 1) return 0;
        started = true;
    }
}
} // namespace trogon
