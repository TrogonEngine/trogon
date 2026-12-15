#include "../../cpp/trogon.hpp"
#include <sqlite3.h>

// Keep save slots in SQLite. A game built without cgo cannot link SQLite,
// and a save must survive a crash halfway through a write. The database
// path is the only argument. The plugin README describes the contract.
namespace {
using trogon::Bytes;
using trogon::Reply;

struct Store {
    sqlite3* db = nullptr;
    // Compiled once and reused by every call.
    sqlite3_stmt *put = nullptr, *get = nullptr, *list = nullptr;

    bool open(const char* path) {
        const auto prepare = [&](const char* sql, sqlite3_stmt** out) {
            return sqlite3_prepare_v2(db, sql, -1, out, nullptr) == SQLITE_OK;
        };
        return sqlite3_open(path, &db) == SQLITE_OK &&
               sqlite3_exec(db, "CREATE TABLE IF NOT EXISTS slots(name TEXT PRIMARY KEY, data BLOB NOT NULL) WITHOUT ROWID",
                            nullptr, nullptr, nullptr) == SQLITE_OK &&
               prepare("INSERT INTO slots VALUES(?1, ?2) ON CONFLICT(name) DO UPDATE SET data = excluded.data", &put) &&
               prepare("SELECT data FROM slots WHERE name = ?1", &get) &&
               prepare("SELECT name, length(data) FROM slots ORDER BY name", &list);
    }

    ~Store() {
        sqlite3_finalize(put);
        sqlite3_finalize(get);
        sqlite3_finalize(list);
        sqlite3_close(db);
    }

    Reply failed() const { return Reply::error(sqlite3_errmsg(db)); }

    static bool named(std::size_t size) { return size >= 1 && size <= 64; }

    // A length-prefixed slot name, then the save. One statement is one
    // transaction: after a crash the slot holds the old save or the new one.
    Reply write(const Bytes& p) {
        if (p.size() < 4) return Reply::error("bad request");
        const std::size_t name = trogon::read32(p.data());
        if (!named(name) || name > p.size() - 4) return Reply::error("bad slot name");
        const auto* text = reinterpret_cast<const char*>(p.data() + 4);
        const auto size = static_cast<int>(p.size() - 4 - name);
        sqlite3_bind_text(put, 1, text, static_cast<int>(name), SQLITE_STATIC);
        sqlite3_bind_blob(put, 2, size ? text + name : "", size, SQLITE_STATIC);
        const bool done = sqlite3_step(put) == SQLITE_DONE;
        sqlite3_reset(put);
        return done ? Reply::ok({}) : failed();
    }

    Reply read(const Bytes& p) {
        if (!named(p.size())) return Reply::error("bad slot name");
        sqlite3_bind_text(get, 1, reinterpret_cast<const char*>(p.data()), static_cast<int>(p.size()), SQLITE_STATIC);
        auto reply = Reply::error("no such slot");
        if (sqlite3_step(get) == SQLITE_ROW) {
            const auto* data = static_cast<const std::uint8_t*>(sqlite3_column_blob(get, 0));
            reply = Reply::ok(Bytes(data, data + sqlite3_column_bytes(get, 0)));
        }
        sqlite3_reset(get);
        return reply;
    }

    // For each slot in name order: name length, name, save size.
    Reply slots() {
        Bytes out;
        int state;
        while ((state = sqlite3_step(list)) == SQLITE_ROW) {
            const auto* name = sqlite3_column_text(list, 0);
            const auto length = static_cast<std::uint32_t>(sqlite3_column_bytes(list, 0));
            std::uint8_t word[4];
            trogon::write32(word, length);
            out.insert(out.end(), word, word + 4);
            out.insert(out.end(), name, name + length);
            trogon::write32(word, static_cast<std::uint32_t>(sqlite3_column_int64(list, 1)));
            out.insert(out.end(), word, word + 4);
        }
        sqlite3_reset(list);
        return state == SQLITE_DONE ? Reply::ok(std::move(out)) : failed();
    }
};
} // namespace

int main(int argc, char** argv) {
    Store store;
    if (argc != 2 || !store.open(argv[1])) {
        std::cerr << "saves: " << (argc == 2 ? sqlite3_errmsg(store.db) : "usage: saves DATABASE") << "\n";
        return 2;
    }
    return trogon::serve([&](std::uint32_t op, const Bytes& payload) {
        if (op == 2) return store.write(payload);
        if (op == 3) return store.read(payload);
        if (op == 4) return store.slots();
        return Reply::error("unknown operation");
    });
}
