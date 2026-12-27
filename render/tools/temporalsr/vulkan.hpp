#pragma once
#include "frame.h"
#include <vulkan/vulkan.h>
#include <mutex>
#include <new>
#include <algorithm>
#include <cstring>
#include <vector>

// The startup lock spans the query and the subsequent vkCreate* call.
template<class Info>
void addExtensions(Info& info, uint32_t count, const char* const* names) {
    static std::vector<const char*> merged;
    merged.clear();
    for (uint32_t j=0; j<info.enabledExtensionCount; ++j) merged.push_back(info.ppEnabledExtensionNames[j]);
    for (uint32_t j=0; j<count; ++j) {
        auto match = [&](const char* current) {return !std::strcmp(current,names[j]);};
        if (std::none_of(merged.begin(),merged.end(),match)) merged.push_back(names[j]);
    }
    info.enabledExtensionCount = uint32_t(merged.size());
    info.ppEnabledExtensionNames = merged.data();
}

struct Images {
    static constexpr VkImageSubresourceRange range{VK_IMAGE_ASPECT_COLOR_BIT,0,1,0,1};
    static constexpr VkFormat formats[]{VK_FORMAT_R16G16B16A16_SFLOAT, VK_FORMAT_R32_SFLOAT,
                                        VK_FORMAT_R16G16_SFLOAT, VK_FORMAT_R16G16B16A16_SFLOAT,
                                        VK_FORMAT_R16G16B16A16_SFLOAT, VK_FORMAT_R16G16B16A16_SFLOAT,
                                        VK_FORMAT_R16G16B16A16_SFLOAT, VK_FORMAT_R16G16B16A16_SFLOAT};
    VkDevice device{};
    VkImageView views[8]{};
    VkImage images[8]{};
    uint32_t widths[8]{}, heights[8]{};

    int count{};
    int create(const Frame& f, const uint64_t* guides=nullptr, bool fullColor=false) {
        count = guides ? 8 : 4;
        device = (VkDevice)f.device;
        for (int i=0; i<count; ++i) {
            images[i] = (VkImage)(i<4 ? f.images[i] : i==7 ? f.images[4] : guides[i-4]);
            bool full = i==3 || (fullColor && i==0);
            widths[i] = full ? f.outWidth : f.width;
            heights[i] = full ? f.outHeight : f.height;
            VkImageViewCreateInfo ci{};
            ci.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
            ci.image = images[i];
            ci.viewType = VK_IMAGE_VIEW_TYPE_2D;
            ci.format = formats[i];
            ci.subresourceRange = range;
            if (auto status = vkCreateImageView(device,&ci,nullptr,&views[i])) return status;
        }
        return 0;
    }

    // The HAL lends GENERAL images. Both SDKs sample the inputs and
    // write the output as storage. Restore all layouts before returning.
    void inputs(VkCommandBuffer cmd, bool begin) const {
        VkImageMemoryBarrier barriers[7]{};
        int n = 0;
        for (int i=0; i<count; ++i) {
            if (i==3) continue;
            auto& b = barriers[n++];
            b.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER;
            b.image = images[i];
            b.subresourceRange = range;
            b.srcQueueFamilyIndex = b.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
            b.oldLayout = begin ? VK_IMAGE_LAYOUT_GENERAL : VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
            b.newLayout = begin ? VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL : VK_IMAGE_LAYOUT_GENERAL;
            b.srcAccessMask = begin ? VK_ACCESS_MEMORY_WRITE_BIT : VK_ACCESS_SHADER_READ_BIT;
            b.dstAccessMask = begin ? VK_ACCESS_SHADER_READ_BIT : VK_ACCESS_MEMORY_READ_BIT|VK_ACCESS_MEMORY_WRITE_BIT;
        }
        vkCmdPipelineBarrier(cmd,VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,
                             0,0,nullptr,0,nullptr,n,barriers);
    }
    ~Images() {
        for (auto view : views) if (view) vkDestroyImageView(device,view,nullptr);
    }
};

inline std::mutex nativeLock;
template<class Context, class... Args>
int record(Frame* f, uint64_t size, uint64_t instance, Args... args) {
    if (!f || size!=sizeof(Frame) || !instance) return -1001;
    std::lock_guard<std::mutex> guard(nativeLock);
    auto* state = (Context*)f->state;
    if (!f->command) {
        delete state;
        f->state = 0;
        return 0;
    }
    if (!state) {
        state = new(std::nothrow) Context;
        if (!state) return -1002;
        f->state = (uint64_t)state;
        if (int err = state->create(*f,args...)) return err;
        if (int err = state->init(*f,(VkInstance)instance)) return err;
    }
    state->inputs((VkCommandBuffer)f->command,true);
    int err = state->execute(*f,args...);
    state->inputs((VkCommandBuffer)f->command,false);
    return err;
}
