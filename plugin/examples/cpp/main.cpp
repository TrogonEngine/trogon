#include "../../cpp/trogon.hpp"
#include <algorithm>

// Choose the first highest-scoring cell. A score of zero rules a cell out.
int main() {
    return trogon::serve([](std::uint32_t op, const trogon::Bytes& scores) {
        if (op != 2) return trogon::Reply::error("unknown operation");
        const auto best = std::max_element(scores.begin(), scores.end());
        if (best == scores.end() || *best == 0) return trogon::Reply::error("no goal");
        trogon::Bytes result(4);
        trogon::write32(result.data(), static_cast<std::uint32_t>(best - scores.begin()));
        return trogon::Reply::ok(std::move(result));
    });
}
