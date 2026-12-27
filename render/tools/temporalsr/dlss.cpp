#include "vulkan.hpp"
#include <nvsdk_ngx_helpers_vk.h>
#include <nvsdk_ngx_helpers_dlssd_vk.h>
#include <nvsdk_ngx_helpers_dlssg_vk.h>
#include <filesystem>
#ifdef _WIN32
#include <windows.h>
#else
#include <dlfcn.h>
#endif

struct Reconstruction {
    Frame base;
    uint64_t guides[3];
    float worldToView[16], viewToClip[16];
};
static_assert(sizeof(Reconstruction)==336 && offsetof(Reconstruction,worldToView)==208);

namespace {
#define NGX(call) do { auto r = (call); if (NVSDK_NGX_FAILED(r)) return int(r); } while (0)

// One NGX session per device, one feature and parameter map per view.
// Calls (including deletion) are serialized in record().
struct DLSS : Images {
    static inline VkDevice active{};
    static inline unsigned users{};
    NVSDK_NGX_Parameter* params{};
    NVSDK_NGX_Handle* feature{};
    bool acquired{};
    VkImageView bias{};
    VkImageView distance{};

    int create(const Frame& f, Reconstruction* rr=nullptr) {
        if (int status = Images::create(f,rr ? rr->guides : nullptr)) return status;
        if (!rr) return 0;
        // The scalar mask shares the auxiliary input, never the storage
        // output. Only the sampled view needs a component mapping.
        VkImageViewCreateInfo ci{};
        ci.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
        ci.image = images[7];
        ci.viewType = VK_IMAGE_VIEW_TYPE_2D;
        ci.format = formats[7];
        ci.subresourceRange = range;
        ci.components.r = VK_COMPONENT_SWIZZLE_A;
        if (auto status = vkCreateImageView(device,&ci,nullptr,&bias)) return status;
        ci.components.r = VK_COMPONENT_SWIZZLE_B;
        return vkCreateImageView(device,&ci,nullptr,&distance);
    }

    int acquire(const Frame& f, VkInstance instance) {
        if (users && active!=device) return -1003;
        if (!users) {
            // Restrict the additional NGX search path to this bridge's directory.
#ifdef _WIN32
            HMODULE module{};
            wchar_t file[32768]{};
            if (!GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS|GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT,
                                    (LPCWSTR)&active,&module) || !GetModuleFileNameW(module,file,32768)) return -1004;
            auto dir = std::filesystem::path(file).parent_path().wstring();
#else
            Dl_info info{};
            if (!dladdr(&active,&info)) return -1004;
            auto dir = std::filesystem::path(info.dli_fname).parent_path().wstring();
#endif
            auto path = dir.c_str();
            NVSDK_NGX_FeatureCommonInfo common{};
            common.PathListInfo = {&path,1};
            NGX(NVSDK_NGX_VULKAN_Init_with_ProjectID(TROGON_PROJECT_ID,NVSDK_NGX_ENGINE_TYPE_CUSTOM,
                "Trogon",L".",instance,(VkPhysicalDevice)f.gpu,device,
                vkGetInstanceProcAddr,vkGetDeviceProcAddr,&common));
            active = device;
        }
        ++users;
        acquired = true;
        NGX(NVSDK_NGX_VULKAN_GetCapabilityParameters(&params));
        return 0;
    }

    int init(const Frame& f, VkInstance instance) {
        if (int err=acquire(f,instance)) return err;
        int available{};
        NGX(params->Get(count==8 ? NVSDK_NGX_Parameter_SuperSamplingDenoising_Available :
                                    NVSDK_NGX_Parameter_SuperSampling_Available,&available));
        if (!available) return -1005;
        NVSDK_NGX_DLSS_Create_Params p{};
        auto quality = f.width==f.outWidth ? NVSDK_NGX_PerfQuality_Value_DLAA :
                       (f.width*2<=f.outWidth ? NVSDK_NGX_PerfQuality_Value_MaxPerf : NVSDK_NGX_PerfQuality_Value_MaxQuality);
        p.Feature = {f.width,f.height,f.outWidth,f.outHeight,quality};
        p.InFeatureCreateFlags = NVSDK_NGX_DLSS_Feature_Flags_MVLowRes |
            NVSDK_NGX_DLSS_Feature_Flags_IsHDR | NVSDK_NGX_DLSS_Feature_Flags_AutoExposure;
        if (count==8) {
            NVSDK_NGX_DLSSD_Create_Params d{};
            d.InDenoiseMode = NVSDK_NGX_DLSS_Denoise_Mode_DLUnified;
            d.InRoughnessMode = NVSDK_NGX_DLSS_Roughness_Mode_Packed;
            d.InUseHWDepth = NVSDK_NGX_DLSS_Depth_Type_HW;
            d.InWidth = f.width;
            d.InHeight = f.height;
            d.InTargetWidth = f.outWidth;
            d.InTargetHeight = f.outHeight;
            d.InPerfQualityValue = quality;
            d.InFeatureCreateFlags = p.InFeatureCreateFlags;
            NGX(NGX_VULKAN_CREATE_DLSSD_EXT1(device,(VkCommandBuffer)f.command,1,1,&feature,params,&d));
            return 0;
        }
        NGX(NGX_VULKAN_CREATE_DLSS_EXT1(device,(VkCommandBuffer)f.command,1,1,&feature,params,&p));
        return 0;
    }

    int execute(const Frame& f, Reconstruction* rr=nullptr) {
        NVSDK_NGX_Resource_VK resources[8]{};
        for (int i=0;i<count;++i) {
            resources[i] = NVSDK_NGX_Create_ImageView_Resource_VK(views[i],images[i],range,formats[i],widths[i],heights[i],i==3);
        }
        if (rr) {
            NVSDK_NGX_VK_DLSSD_Eval_Params d{};
            d.pInColor = &resources[0];
            d.pInDepth = &resources[1];
            d.pInMotionVectors = &resources[2];
            d.pInOutput = &resources[3];
            d.pInDiffuseAlbedo = &resources[4];
            d.pInSpecularAlbedo = &resources[5];
            d.pInNormals = &resources[6];
            auto mask = NVSDK_NGX_Create_ImageView_Resource_VK(bias,images[7],range,formats[7],widths[7],heights[7],false);
            auto hit = NVSDK_NGX_Create_ImageView_Resource_VK(distance,images[7],range,formats[7],widths[7],heights[7],false);
            if (f.generate & 4) d.pInBiasCurrentColorMask = &mask;
            if (f.generate & 2) {
                d.pInSpecularHitDistance = &hit;
                d.pInMotionVectorsReflections = &resources[7];
            }
            d.pInWorldToViewMatrix = rr->worldToView;
            d.pInViewToClipMatrix = rr->viewToClip;
            d.InRenderSubrectDimensions = {f.width,f.height};
            d.InMVScaleX = float(f.width);
            d.InMVScaleY = float(f.height);
            d.InJitterOffsetX = f.jitterX;
            d.InJitterOffsetY = f.jitterY;
            d.InReset = f.reset;
            d.InFrameTimeDeltaInMsec = f.elapsed;
            d.InPreExposure = 1;
            NGX(NGX_VULKAN_EVALUATE_DLSSD_EXT((VkCommandBuffer)f.command,feature,params,&d));
            return 0;
        }
        NVSDK_NGX_VK_DLSS_Eval_Params p{};
        p.Feature.pInColor = &resources[0];
        p.pInDepth = &resources[1];
        p.pInMotionVectors = &resources[2];
        p.Feature.pInOutput = &resources[3];
        p.InRenderSubrectDimensions = {f.width,f.height};
        p.InMVScaleX = float(f.width);
        p.InMVScaleY = float(f.height);
        p.InJitterOffsetX = f.jitterX;
        p.InJitterOffsetY = f.jitterY;
        p.InReset = f.reset;
        p.InFrameTimeDeltaInMsec = f.elapsed;
        p.InPreExposure = 1;
        NGX(NGX_VULKAN_EVALUATE_DLSS_EXT((VkCommandBuffer)f.command,feature,params,&p));
        return 0;
    }

    ~DLSS() {
        if (bias) vkDestroyImageView(device,bias,nullptr);
        if (distance) vkDestroyImageView(device,distance,nullptr);
        if (feature) NVSDK_NGX_VULKAN_ReleaseFeature(feature);
        if (params) NVSDK_NGX_VULKAN_DestroyParameters(params);
        if (acquired && !--users) {
            NVSDK_NGX_VULKAN_Shutdown1(device);
            active = nullptr;
        }
    }
};
}
EXPORT int trogon_dlss(Frame* f, uint64_t size, uint64_t instance) try {
    return record<DLSS>(f,size,instance);
} catch (...) { return -1006; }
EXPORT int trogon_dlssd(Reconstruction* rr, uint64_t size, uint64_t instance) try {
    if (!rr || size!=sizeof(Reconstruction)) return -1001;
    return record<DLSS>(&rr->base,sizeof(Frame),instance,rr);
} catch (...) { return -1006; }

// Matches temporalsr.FrameGeneration. One midpoint, before the HUD.
struct Generation {
    uint64_t state, gpu, device, command, images[5], index;
    uint32_t width, height, renderWidth, renderHeight, count, step, reset, hdr;
    float jitterX, jitterY, nearZ, farZ, fov, aspect;
    float viewToClip[16], clipToView[16], clipToPrev[16], prevToClip[16];
    float eye[3], up[3], right[3], forward[3];
};
static_assert(sizeof(Generation)==440 && offsetof(Generation,viewToClip)==136);

namespace {
struct DLSSG : DLSS {
    int create(const Frame& f, Generation*) {
        return Images::create(f,nullptr,true);
    }
    int init(const Frame& f,VkInstance instance) {
        if (int err=acquire(f,instance)) return err;
        int available{};
        NGX(params->Get(NVSDK_NGX_Parameter_FrameGeneration_Available,&available));
        if (!available) return -1005;
        NVSDK_NGX_DLSSG_Create_Params p{};
        p.Width = f.outWidth;
        p.Height = f.outHeight;
        p.RenderWidth = f.width;
        p.RenderHeight = f.height;
        p.NativeBackbufferFormat = formats[0];
        NGX(NGX_VK_CREATE_DLSSG((VkCommandBuffer)f.command,1,1,&feature,params,&p));
        return 0;
    }

    int execute(const Frame& f, Generation* g) {
        NVSDK_NGX_Resource_VK res[4]{};
        for (int i=0; i<4; ++i) {
            res[i] = NVSDK_NGX_Create_ImageView_Resource_VK(views[i],images[i],range,formats[i],widths[i],heights[i],i==3);
        }
        NVSDK_NGX_VK_DLSSG_Eval_Params p{};
        p.pBackbuffer = p.pHudless = &res[0];
        p.pDepth = &res[1];
        p.pMVecs = &res[2];
        p.pOutputInterpFrame = &res[3];
        NVSDK_NGX_DLSSG_Opt_Eval_Params o{};
        o.multiFrameCount = g->count;
        o.multiFrameIndex = g->step;
        std::memcpy(o.cameraViewToClip,g->viewToClip,sizeof(g->viewToClip));
        std::memcpy(o.clipToCameraView,g->clipToView,sizeof(g->clipToView));
        std::memcpy(o.clipToPrevClip,g->clipToPrev,sizeof(g->clipToPrev));
        std::memcpy(o.prevClipToClip,g->prevToClip,sizeof(g->prevToClip));
        for (int i=0;i<4;++i) o.clipToLensClip[i][i]=1;
        std::memcpy(o.cameraPos,g->eye,sizeof(g->eye));
        std::memcpy(o.cameraUp,g->up,sizeof(g->up));
        std::memcpy(o.cameraRight,g->right,sizeof(g->right));
        std::memcpy(o.cameraFwd,g->forward,sizeof(g->forward));
        o.cameraNear = g->nearZ;
        o.cameraFar = g->farZ;
        o.cameraFOV = g->fov;
        o.cameraAspectRatio = g->aspect;
        o.jitterOffset[0] = g->jitterX;
        o.jitterOffset[1] = g->jitterY;
        o.mvecScale[0] = o.mvecScale[1] = 1;
        o.cameraMotionIncluded = true;
        o.reset = g->reset!=0;
        o.colorBuffersHDR = g->hdr!=0;
        o.mvecsSubrectSize = o.depthSubrectSize = {f.width,f.height};
        o.hudLessSubrectSize = o.backbufferSubrectSize = o.outputInterpSubrectSize = {f.outWidth,f.outHeight};
        auto result = NGX_VK_EVALUATE_DLSSG((VkCommandBuffer)f.command,feature,params,&p,&o);
        if (result == NVSDK_NGX_Result_FAIL_FeatureNotSupported) return -1005;
        NGX(result);
        return 0;
    }
};
}

EXPORT int trogon_dlssg(Generation* g,uint64_t size,uint64_t instance) try {
    if (!g || size!=sizeof(Generation)) return -1001;
    Frame f{};
    f.state=g->state;
    f.command=g->command;
    f.gpu=g->gpu;
    f.device=g->device;
    f.width=g->renderWidth;
    f.height=g->renderHeight;
    f.outWidth=g->width;
    f.outHeight=g->height;
    for (int i=0;i<3;++i) f.images[i]=g->images[i];
    f.images[3]=g->images[4];
    int status=record<DLSSG>(&f,sizeof(Frame),instance,g);
    g->state=f.state;
    return status;
} catch (...) { return -1006; }

EXPORT int trogon_dlssg_requirements(void* createInfo,uint64_t gpu,uint64_t instance) try {
    if (!createInfo) return -1001;
    NVSDK_NGX_FeatureDiscoveryInfo query{};
    query.SDKVersion=NVSDK_NGX_Version_API;
    query.FeatureID=NVSDK_NGX_Feature_FrameGeneration;
    query.Identifier.IdentifierType=NVSDK_NGX_Application_Identifier_Type_Project_Id;
    query.Identifier.v.ProjectDesc={TROGON_PROJECT_ID,NVSDK_NGX_ENGINE_TYPE_CUSTOM,"Trogon"};
    query.ApplicationDataPath=L".";
    uint32_t count{};
    VkExtensionProperties* props{};
    if (instance) {
        NGX(NVSDK_NGX_VULKAN_GetFeatureDeviceExtensionRequirements((VkInstance)instance,(VkPhysicalDevice)gpu,&query,&count,&props));
    } else {
        NGX(NVSDK_NGX_VULKAN_GetFeatureInstanceExtensionRequirements(&query,&count,&props));
    }
    std::vector<const char*> names;
    for (uint32_t i=0;i<count;++i) names.push_back(props[i].extensionName);
    if (instance) addExtensions(*static_cast<VkDeviceCreateInfo*>(createInfo),count,names.data());
    else addExtensions(*static_cast<VkInstanceCreateInfo*>(createInfo),count,names.data());
    return 0;
} catch (...) { return -1006; }
