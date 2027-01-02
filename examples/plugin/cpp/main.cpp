#include "../../../content/plugin/cpp/trogon.hpp"
#include <unordered_map>

// Steer a crowd toward a goal. The process keeps the level and one distance
// field per goal between calls, so a tick costs one request and one table
// lookup per agent. The plugin README describes the contract.
namespace {
using trogon::Bytes;
using trogon::Reply;
using Field = std::vector<std::uint32_t>;

constexpr std::uint32_t far = 0xffffffff;

struct Service {
    std::uint32_t width = 0, height = 0, built = 0, reused = 0;
    Bytes solid;
    std::unordered_map<std::uint32_t, Field> fields; // distance to each goal, by cell

    // Directions are 1 +x, 2 -x, 3 +z and 4 -z. Off the grid is far.
    std::uint32_t neighbour(std::uint32_t at, int dir) const {
        const std::uint32_t x = at % width, z = at / width;
        if (dir == 1) return x + 1 < width ? at + 1 : far;
        if (dir == 2) return x > 0 ? at - 1 : far;
        if (dir == 3) return z + 1 < height ? at + width : far;
        return z > 0 ? at - width : far;
    }

    // Replace the level and drop the fields computed for the old one.
    Reply load(const Bytes& p) {
        if (p.size() < 8) return Reply::error("bad level");
        const std::uint64_t w = trogon::read32(p.data()), h = trogon::read32(p.data() + 4);
        if (w == 0 || h == 0 || w * h != p.size() - 8) return Reply::error("bad level");
        width = static_cast<std::uint32_t>(w);
        height = static_cast<std::uint32_t>(h);
        solid.assign(p.begin() + 8, p.end());
        fields.clear();
        return Reply::ok({});
    }

    // Flood outward from the goal once, then serve every later batch.
    const Field& field(std::uint32_t goal) {
        if (const auto found = fields.find(goal); found != fields.end()) {
            ++reused;
            return found->second;
        }
        if (fields.size() >= 64) fields.clear();
        Field dist(solid.size(), far), queue{goal};
        dist[goal] = 0;
        for (std::size_t head = 0; head < queue.size(); ++head) {
            const auto at = queue[head];
            for (int dir = 1; dir <= 4; ++dir) {
                const auto next = neighbour(at, dir);
                if (next != far && solid[next] == 0 && dist[next] == far) {
                    dist[next] = dist[at] + 1;
                    queue.push_back(next);
                }
            }
        }
        ++built;
        return fields[goal] = std::move(dist);
    }

    // One byte per agent: 0 arrived, a direction, or 255 for no route.
    Reply steps(const Bytes& p) {
        const auto cells = static_cast<std::uint32_t>(solid.size());
        if (cells == 0) return Reply::error("no level loaded");
        if (p.size() < 4 || p.size() % 4 != 0) return Reply::error("bad batch");
        const auto goal = trogon::read32(p.data());
        if (goal >= cells || solid[goal] != 0) return Reply::error("bad goal");
        const Field& dist = field(goal);
        Bytes out;
        out.reserve(p.size() / 4 - 1);
        for (std::size_t i = 4; i < p.size(); i += 4) {
            const auto at = trogon::read32(p.data() + i);
            if (at >= cells) return Reply::error("agent outside level");
            std::uint8_t step = dist[at] == far ? 255 : 0;
            for (int dir = 1; dir <= 4 && step == 0; ++dir) {
                const auto next = neighbour(at, dir);
                if (next != far && dist[next] < dist[at]) step = static_cast<std::uint8_t>(dir);
            }
            out.push_back(step);
        }
        return Reply::ok(std::move(out));
    }
};
} // namespace

int main() {
    Service service;
    return trogon::serve([&](std::uint32_t op, const Bytes& payload) {
        if (op == 2) return service.load(payload);
        if (op == 3) return service.steps(payload);
        if (op != 4) return Reply::error("unknown operation");
        Bytes stats(8);
        trogon::write32(stats.data(), service.built);
        trogon::write32(stats.data() + 4, service.reused);
        return Reply::ok(std::move(stats));
    });
}
