# Source from the graphics checks. Refuse a software renderer, an ambiguous
# driver selection or a device different from the requested vendor.
select_vulkan_device() {
    local vendor icd summary
    case "$1" in
        intel) vendor=0x8086; icd=intel ;;
        nvidia) vendor=0x10de; icd=nvidia ;;
        amd) vendor=0x1002; icd=radeon ;;
        *) echo 'Select intel, amd or nvidia' >&2; return 2 ;;
    esac
    export VK_DRIVER_FILES="${TROGON_VK_ICD:-/usr/share/vulkan/icd.d/${icd}_icd.x86_64.json}"
    if [[ ! -f "$VK_DRIVER_FILES" ]]; then
        echo "Missing Vulkan driver descriptor $VK_DRIVER_FILES" >&2
        return 1
    fi
    summary=$(vulkaninfo --summary)
    if ! awk -v id="$vendor" '
        $1 == "vendorID" { cards++; if (tolower($3) != id) wrong=1 }
        $1 == "deviceType" && $3 ~ /^PHYSICAL_DEVICE_TYPE_(DISCRETE|INTEGRATED)_GPU$/ {physical++}
        END { exit (wrong || cards != 1 || physical != 1) }
    ' <<< "$summary"; then
        echo "Expected one physical $1 Vulkan device. Check TROGON_VK_ICD." >&2
        return 1
    fi
    grep -E 'deviceName|driverInfo|vendorID' <<< "$summary"
}
