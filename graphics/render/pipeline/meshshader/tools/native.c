// A dedicated offscreen device. Geometry, pipeline and attachments live
// across frames. Native state never holds pointers to Go memory.
#include "native.h"
#include <vulkan/vulkan.h>
#include <stdlib.h>
#include <string.h>

#define TRY(call) do { result = (call); if (result != VK_SUCCESS) goto done; } while (0)

typedef struct {
    VkDeviceMemory memory;
    VkBuffer buffer;
    VkImage image;
    VkImageView view;
} Allocation;

static VkResult bind_memory(VkPhysicalDevice gpu, VkDevice device, Allocation *a) {
    VkMemoryRequirements req;
    VkMemoryPropertyFlags flags;
    if (a->image) {
        vkGetImageMemoryRequirements(device, a->image, &req);
        flags = VK_MEMORY_PROPERTY_DEVICE_LOCAL_BIT;
    } else {
        vkGetBufferMemoryRequirements(device, a->buffer, &req);
        flags = VK_MEMORY_PROPERTY_HOST_VISIBLE_BIT | VK_MEMORY_PROPERTY_HOST_COHERENT_BIT;
    }
    VkPhysicalDeviceMemoryProperties props;
    vkGetPhysicalDeviceMemoryProperties(gpu, &props);
    for (uint32_t i = 0; i < props.memoryTypeCount; i++) {
        if (!(req.memoryTypeBits & (1u << i)) ||
            (props.memoryTypes[i].propertyFlags & flags) != flags) continue;
        VkMemoryAllocateInfo info = {
            .sType = VK_STRUCTURE_TYPE_MEMORY_ALLOCATE_INFO,
            .allocationSize = req.size, .memoryTypeIndex = i
        };
        VkResult err = vkAllocateMemory(device, &info, NULL, &a->memory);
        if (err != VK_SUCCESS) return err;
        if (a->image) return vkBindImageMemory(device, a->image, a->memory, 0);
        return vkBindBufferMemory(device, a->buffer, a->memory, 0);
    }
    return VK_ERROR_FEATURE_NOT_PRESENT;
}

static VkResult choose_gpu(VkInstance instance, VkPhysicalDevice *selected,
                           uint32_t *family, uint32_t width, uint32_t height,
                           uint32_t bytes, uint32_t groups) {
    VkResult result;
    uint32_t count = 0;
    VkPhysicalDevice *devices = NULL;
    TRY(vkEnumeratePhysicalDevices(instance, &count, NULL));
    if (!count) return VK_ERROR_FEATURE_NOT_PRESENT;
    devices = calloc(count, sizeof(*devices));
    if (!devices) return VK_ERROR_OUT_OF_HOST_MEMORY;
    TRY(vkEnumeratePhysicalDevices(instance, &count, devices));
    result = VK_ERROR_FEATURE_NOT_PRESENT;
    for (uint32_t i = 0; i < count; i++) {
        VkPhysicalDevice gpu = devices[i];
        VkPhysicalDeviceMeshShaderPropertiesEXT limits = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_MESH_SHADER_PROPERTIES_EXT
        };
        VkPhysicalDeviceProperties2 props = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2, .pNext = &limits
        };
        vkGetPhysicalDeviceProperties2(gpu, &props);
        if (props.properties.apiVersion < VK_API_VERSION_1_3 ||
            props.properties.limits.maxStorageBufferRange < bytes ||
            props.properties.limits.maxImageDimension2D < width ||
            props.properties.limits.maxImageDimension2D < height ||
            limits.maxMeshOutputVertices < 64 || limits.maxMeshOutputPrimitives < 64 ||
            limits.maxMeshWorkGroupInvocations < 32 || limits.maxMeshWorkGroupSize[0] < 32 ||
            limits.maxMeshWorkGroupCount[0] < groups || limits.maxMeshWorkGroupTotalCount < groups) continue;
        VkPhysicalDeviceMeshShaderFeaturesEXT mesh = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_MESH_SHADER_FEATURES_EXT
        };
        VkPhysicalDeviceVulkan13Features features13 = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_VULKAN_1_3_FEATURES, .pNext = &mesh
        };
        VkPhysicalDeviceFeatures2 features = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FEATURES_2, .pNext = &features13
        };
        vkGetPhysicalDeviceFeatures2(gpu, &features);
        if (!mesh.meshShader || !features13.dynamicRendering || !features13.maintenance4) continue;
        uint32_t n = 0;
        vkGetPhysicalDeviceQueueFamilyProperties(gpu, &n, NULL);
        VkQueueFamilyProperties *queues = calloc(n, sizeof(*queues));
        if (!queues) { result = VK_ERROR_OUT_OF_HOST_MEMORY; goto done; }
        vkGetPhysicalDeviceQueueFamilyProperties(gpu, &n, queues);
        for (uint32_t q = 0; q < n; q++) {
            if (queues[q].queueCount && (queues[q].queueFlags & VK_QUEUE_GRAPHICS_BIT)) {
                *selected = gpu;
                *family = q;
                result = VK_SUCCESS;
                break;
            }
        }
        free(queues);
        if (result == VK_SUCCESS) break;
    }
done:
    free(devices);
    return result;
}

struct MeshScene {
    VkInstance instance;
    VkDevice device;
    VkQueue queue;
    VkDescriptorSetLayout set_layout;
    VkDescriptorPool descriptors;
    VkDescriptorSet set;
    VkPipelineLayout layout;
    VkPipeline pipeline;
    VkCommandPool pool;
    VkCommandBuffer cmd;
    PFN_vkCmdDrawMeshTasksEXT draw;
    Allocation a[4]; // storage buffer, readback, colour, depth
    VkImageMemoryBarrier barriers[2];
    VkRenderingAttachmentInfo attachments[2];
    VkRect2D rect;
};

void trogon_mesh_close(MeshScene *s) {
    if (s->device) {
        vkDestroyCommandPool(s->device,s->pool,NULL);
        vkDestroyPipeline(s->device,s->pipeline,NULL);

        vkDestroyPipelineLayout(s->device,s->layout,NULL);
        vkDestroyDescriptorPool(s->device,s->descriptors,NULL);
        vkDestroyDescriptorSetLayout(s->device,s->set_layout,NULL);
        for (int i=0; i<4; i++) {
            vkDestroyImageView(s->device,s->a[i].view,NULL);
            vkDestroyImage(s->device,s->a[i].image,NULL);
            vkDestroyBuffer(s->device,s->a[i].buffer,NULL);
            vkFreeMemory(s->device,s->a[i].memory,NULL);
        }
        vkDestroyDevice(s->device,NULL);
    }
    if (s->instance) vkDestroyInstance(s->instance,NULL);
    free(s);
}

int trogon_mesh_open(MeshScene **out, uint32_t w, uint32_t h,
                     const void *data, uint32_t bytes, uint32_t groups,
                     const void *ms, uint32_t ms_size, const void *fs, uint32_t fs_size) {
    MeshScene *s = calloc(1, sizeof(*s));
    if (!s) return VK_ERROR_OUT_OF_HOST_MEMORY;
    VkResult result;
    VkPhysicalDevice gpu = VK_NULL_HANDLE;
    uint32_t family = 0;
    VkShaderModule modules[2] = {0};
    VkApplicationInfo app = {
        .sType = VK_STRUCTURE_TYPE_APPLICATION_INFO,
        .pApplicationName = "Trogon mesh scene", .apiVersion = VK_API_VERSION_1_3
    };
    VkInstanceCreateInfo create = {
        .sType = VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO, .pApplicationInfo = &app
    };
    TRY(vkCreateInstance(&create, NULL, &s->instance));
    TRY(choose_gpu(s->instance, &gpu, &family, w, h, bytes, groups));
    float priority = 1.0f;
    VkDeviceQueueCreateInfo queue_info = {
        .sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO,
        .queueFamilyIndex = family, .queueCount = 1, .pQueuePriorities = &priority
    };
    VkPhysicalDeviceMeshShaderFeaturesEXT mesh = {
        .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_MESH_SHADER_FEATURES_EXT, .meshShader = VK_TRUE
    };
    VkPhysicalDeviceVulkan13Features v13 = {
        .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_VULKAN_1_3_FEATURES, .pNext = &mesh,
        .dynamicRendering = VK_TRUE, .maintenance4 = VK_TRUE
    };
    const char *extension = VK_EXT_MESH_SHADER_EXTENSION_NAME;
    VkDeviceCreateInfo dev_info = {
        .sType = VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO, .pNext = &v13,
        .queueCreateInfoCount = 1, .pQueueCreateInfos = &queue_info,
        .enabledExtensionCount = 1, .ppEnabledExtensionNames = &extension
    };
    TRY(vkCreateDevice(gpu, &dev_info, NULL, &s->device));
    s->draw = (PFN_vkCmdDrawMeshTasksEXT)
        vkGetDeviceProcAddr(s->device, "vkCmdDrawMeshTasksEXT");
    if (!s->draw) { result = VK_ERROR_EXTENSION_NOT_PRESENT; goto done; }
    vkGetDeviceQueue(s->device, family, 0, &s->queue);

    const VkDeviceSize output_bytes = (VkDeviceSize)w * h * 4;
    for (int i = 0; i < 2; i++) {
        VkBufferCreateInfo buf = {
            .sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO, .size = i ? output_bytes : bytes,
            .usage = i ? VK_BUFFER_USAGE_TRANSFER_DST_BIT : VK_BUFFER_USAGE_STORAGE_BUFFER_BIT
        };
        TRY(vkCreateBuffer(s->device, &buf, NULL, &s->a[i].buffer));
        TRY(bind_memory(gpu, s->device, &s->a[i]));
    }
    void *mapped;
    TRY(vkMapMemory(s->device, s->a[0].memory, 0, bytes, 0, &mapped));
    memcpy(mapped, data, bytes);
    vkUnmapMemory(s->device, s->a[0].memory);

    const VkFormat formats[2] = {VK_FORMAT_R8G8B8A8_UNORM, VK_FORMAT_D32_SFLOAT};
    for (int i = 0; i < 2; i++) {
        Allocation *target = &s->a[2+i];
        VkImageCreateInfo image = {
            .sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO,
            .imageType = VK_IMAGE_TYPE_2D, .format = formats[i], .extent = {w,h,1},
            .mipLevels = 1, .arrayLayers = 1, .samples = VK_SAMPLE_COUNT_1_BIT,
            .usage = i ? VK_IMAGE_USAGE_DEPTH_STENCIL_ATTACHMENT_BIT :
                         VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT | VK_IMAGE_USAGE_TRANSFER_SRC_BIT
        };
        TRY(vkCreateImage(s->device, &image, NULL, &target->image));
        TRY(bind_memory(gpu, s->device, target));
        VkImageViewCreateInfo view = {
            .sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO, .image = target->image,
            .viewType = VK_IMAGE_VIEW_TYPE_2D, .format = formats[i],
            .subresourceRange = {i ? VK_IMAGE_ASPECT_DEPTH_BIT : VK_IMAGE_ASPECT_COLOR_BIT,0,1,0,1}
        };
        TRY(vkCreateImageView(s->device, &view, NULL, &target->view));
        s->barriers[i] = (VkImageMemoryBarrier){
            .sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER, .image = target->image,
            .srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED, .dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED,
            .subresourceRange = view.subresourceRange,
            .dstAccessMask = i ? VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_WRITE_BIT | VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_READ_BIT :
                                 VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT,
            .newLayout = i ? VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL : VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL
        };
        s->attachments[i] = (VkRenderingAttachmentInfo){
            .sType = VK_STRUCTURE_TYPE_RENDERING_ATTACHMENT_INFO,
            .imageView = target->view, .imageLayout = s->barriers[i].newLayout,
            .loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR, .storeOp = i ? VK_ATTACHMENT_STORE_OP_DONT_CARE : VK_ATTACHMENT_STORE_OP_STORE
        };
    }
    VkDescriptorSetLayoutBinding binding = {
        .descriptorType = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER, .descriptorCount = 1,
        .stageFlags = VK_SHADER_STAGE_MESH_BIT_EXT
    };
    VkDescriptorSetLayoutCreateInfo set_info = {
        .sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO, .bindingCount = 1, .pBindings = &binding
    };
    TRY(vkCreateDescriptorSetLayout(s->device, &set_info, NULL, &s->set_layout));
    VkDescriptorPoolSize pool_size = {VK_DESCRIPTOR_TYPE_STORAGE_BUFFER, 1};
    VkDescriptorPoolCreateInfo desc_info = {
        .sType = VK_STRUCTURE_TYPE_DESCRIPTOR_POOL_CREATE_INFO, .maxSets = 1,
        .poolSizeCount = 1, .pPoolSizes = &pool_size
    };
    TRY(vkCreateDescriptorPool(s->device, &desc_info, NULL, &s->descriptors));
    VkDescriptorSetAllocateInfo alloc = {
        .sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO, .descriptorPool = s->descriptors,
        .descriptorSetCount = 1, .pSetLayouts = &s->set_layout
    };
    TRY(vkAllocateDescriptorSets(s->device, &alloc, &s->set));
    VkDescriptorBufferInfo storage = {.buffer = s->a[0].buffer, .range = bytes};
    VkWriteDescriptorSet write = {
        .sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET, .dstSet = s->set,
        .descriptorType = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER, .descriptorCount = 1, .pBufferInfo = &storage
    };
    vkUpdateDescriptorSets(s->device, 1, &write, 0, NULL);
    VkPushConstantRange range = {VK_SHADER_STAGE_MESH_BIT_EXT, 0, 128};
    VkPipelineLayoutCreateInfo layout_info = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO,
        .setLayoutCount = 1, .pSetLayouts = &s->set_layout,
        .pushConstantRangeCount = 1, .pPushConstantRanges = &range
    };
    TRY(vkCreatePipelineLayout(s->device, &layout_info, NULL, &s->layout));
    VkPipelineShaderStageCreateInfo stages[2];
    for (int i = 0; i < 2; i++) {
        VkShaderModuleCreateInfo module = {
            .sType = VK_STRUCTURE_TYPE_SHADER_MODULE_CREATE_INFO, .codeSize = i ? fs_size : ms_size,
            .pCode = i ? fs : ms
        };
        TRY(vkCreateShaderModule(s->device, &module, NULL, &modules[i]));
        stages[i] = (VkPipelineShaderStageCreateInfo){
            .sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO,
            .stage = i ? VK_SHADER_STAGE_FRAGMENT_BIT : VK_SHADER_STAGE_MESH_BIT_EXT,
            .module = modules[i], .pName = "main"
        };
    }
    VkViewport viewport = {0,0,(float)w,(float)h,0,1};
    s->rect = (VkRect2D){{0,0},{w,h}};
    VkPipelineViewportStateCreateInfo viewport_state = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_VIEWPORT_STATE_CREATE_INFO,
        .viewportCount = 1, .pViewports = &viewport, .scissorCount = 1, .pScissors = &s->rect
    };
    VkPipelineRasterizationStateCreateInfo raster = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_RASTERIZATION_STATE_CREATE_INFO, .lineWidth = 1
    };
    VkPipelineMultisampleStateCreateInfo sampling = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_MULTISAMPLE_STATE_CREATE_INFO, .rasterizationSamples = VK_SAMPLE_COUNT_1_BIT
    };
    VkPipelineColorBlendAttachmentState blend = {.colorWriteMask = 15};
    VkPipelineColorBlendStateCreateInfo color = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_COLOR_BLEND_STATE_CREATE_INFO,
        .attachmentCount = 1, .pAttachments = &blend
    };
    VkPipelineDepthStencilStateCreateInfo depth = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_DEPTH_STENCIL_STATE_CREATE_INFO,
        .depthTestEnable = VK_TRUE, .depthWriteEnable = VK_TRUE, .depthCompareOp = VK_COMPARE_OP_GREATER
    };
    VkPipelineRenderingCreateInfo formats_info = {
        .sType = VK_STRUCTURE_TYPE_PIPELINE_RENDERING_CREATE_INFO,
        .colorAttachmentCount = 1, .pColorAttachmentFormats = formats, .depthAttachmentFormat = formats[1]
    };
    VkGraphicsPipelineCreateInfo graphics = {
        .sType = VK_STRUCTURE_TYPE_GRAPHICS_PIPELINE_CREATE_INFO, .pNext = &formats_info,
        .stageCount = 2, .pStages = stages, .pViewportState = &viewport_state,
        .pRasterizationState = &raster, .pMultisampleState = &sampling,
        .pDepthStencilState = &depth, .pColorBlendState = &color, .layout = s->layout
    };
    TRY(vkCreateGraphicsPipelines(s->device, VK_NULL_HANDLE, 1, &graphics, NULL, &s->pipeline));
    VkCommandPoolCreateInfo pool_info = {
        .sType = VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO, .queueFamilyIndex = family
    };
    TRY(vkCreateCommandPool(s->device, &pool_info, NULL, &s->pool));
    VkCommandBufferAllocateInfo cmd_info = {
        .sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO,
        .commandPool = s->pool, .commandBufferCount = 1
    };
    TRY(vkAllocateCommandBuffers(s->device, &cmd_info, &s->cmd));
done:
    if (s->device) {
        for (int i=0; i<2; i++) vkDestroyShaderModule(s->device,modules[i],NULL);
    }
    if (result == VK_SUCCESS) *out = s;
    else trogon_mesh_close(s);
    return result;
}

int trogon_mesh_render(MeshScene *s, const uint32_t *commands, uint32_t count, void *pixels) {
    VkResult result;
    uint32_t w = s->rect.extent.width, h = s->rect.extent.height;
    const VkDeviceSize output_bytes = (VkDeviceSize)w*h*4;
    void *mapped;
    // The previous submission completed before returning its pixels.
    TRY(vkResetCommandPool(s->device, s->pool, 0));
    VkCommandBufferBeginInfo begin = {
        .sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO, .flags = VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT
    };
    TRY(vkBeginCommandBuffer(s->cmd, &begin));
    vkCmdPipelineBarrier(s->cmd, VK_PIPELINE_STAGE_TOP_OF_PIPE_BIT,
        VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT | VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT |
        VK_PIPELINE_STAGE_LATE_FRAGMENT_TESTS_BIT, 0, 0,NULL,0,NULL,2,s->barriers);
    VkRenderingInfo render = {
        .sType = VK_STRUCTURE_TYPE_RENDERING_INFO, .renderArea = s->rect, .layerCount = 1,
        .colorAttachmentCount = 1, .pColorAttachments = s->attachments, .pDepthAttachment = s->attachments+1
    };
    vkCmdBeginRendering(s->cmd, &render);
    vkCmdBindPipeline(s->cmd, VK_PIPELINE_BIND_POINT_GRAPHICS, s->pipeline);
    vkCmdBindDescriptorSets(s->cmd, VK_PIPELINE_BIND_POINT_GRAPHICS, s->layout, 0, 1, &s->set, 0, NULL);
    for (uint32_t i = 0; i < count; i++, commands += 33) {
        vkCmdPushConstants(s->cmd, s->layout, VK_SHADER_STAGE_MESH_BIT_EXT, 0, 128, commands);
        s->draw(s->cmd, commands[32], 1, 1);
    }
    vkCmdEndRendering(s->cmd);
    VkImageMemoryBarrier copy = s->barriers[0];
    copy.oldLayout = copy.newLayout;
    copy.newLayout = VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL;
    copy.srcAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT;
    copy.dstAccessMask = VK_ACCESS_TRANSFER_READ_BIT;
    vkCmdPipelineBarrier(s->cmd, VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT,
        VK_PIPELINE_STAGE_TRANSFER_BIT, 0, 0,NULL,0,NULL,1,&copy);
    VkBufferImageCopy region = {
        .imageSubresource = {VK_IMAGE_ASPECT_COLOR_BIT,0,0,1}, .imageExtent = {w,h,1}
    };
    vkCmdCopyImageToBuffer(s->cmd, s->a[2].image, VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL,s->a[1].buffer,1,&region);
    VkMemoryBarrier host = {
        .sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
        .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT, .dstAccessMask = VK_ACCESS_HOST_READ_BIT
    };
    vkCmdPipelineBarrier(s->cmd,VK_PIPELINE_STAGE_TRANSFER_BIT,VK_PIPELINE_STAGE_HOST_BIT,0,1,&host,0,NULL,0,NULL);
    TRY(vkEndCommandBuffer(s->cmd));
    VkSubmitInfo submit = {
        .sType = VK_STRUCTURE_TYPE_SUBMIT_INFO, .commandBufferCount = 1, .pCommandBuffers = &s->cmd
    };
    TRY(vkQueueSubmit(s->queue, 1, &submit, VK_NULL_HANDLE));
    TRY(vkQueueWaitIdle(s->queue));
    TRY(vkMapMemory(s->device,s->a[1].memory,0,output_bytes,0,&mapped));
    memcpy(pixels,mapped,output_bytes);
    vkUnmapMemory(s->device,s->a[1].memory);
done:
    return result;
}
