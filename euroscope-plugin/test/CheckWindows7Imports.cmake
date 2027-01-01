# Catch Windows 8+ imports, from newer MSVC STL builds or from calling a newer API directly.
function(check_windows7_imports dll)
    execute_process(
        COMMAND dumpbin /nologo /imports "${dll}"
        RESULT_VARIABLE result
        OUTPUT_VARIABLE imports
        ERROR_VARIABLE error
    )
    if(NOT result STREQUAL "0")
        message(FATAL_ERROR "Could not inspect ${dll} imports (${result})\n${imports}\n${error}")
    endif()
    if(imports MATCHES "[ \t](CreateFile2|GetSystemTimePreciseAsFileTime|WaitOnAddress|WakeByAddressSingle|WakeByAddressAll|ActivateAudioInterfaceAsync)[ \t\r\n]")
        message(FATAL_ERROR "${dll} imports ${CMAKE_MATCH_1}, which Windows 7 lacks")
    endif()
endfunction()

foreach(dll IN ITEMS FlightStripsPlugin.dll FlightStripsPluginCore.dll)
    check_windows7_imports("${PLUGIN_BIN_DIR}/${dll}")
endforeach()

# The Visual Studio developer shell selects the redistributable for the toolset.
# EuroScopePlugInDll.dll also brings in the MFC runtime.
file(TO_CMAKE_PATH "$ENV{VCToolsRedistDir}" redist_dir)
if(redist_dir STREQUAL "")
    message(FATAL_ERROR "VCToolsRedistDir is unset. Run this check in a Visual Studio developer shell.")
endif()

foreach(runtime IN ITEMS
        "Microsoft.VC*.CRT/msvcp140.dll"
        "Microsoft.VC*.CRT/msvcp140_atomic_wait.dll"
        "Microsoft.VC*.CRT/vcruntime140.dll"
        "Microsoft.VC*.MFC/mfc140.dll")
    file(GLOB dll_paths LIST_DIRECTORIES FALSE "${redist_dir}/x86/${runtime}")
    list(LENGTH dll_paths dll_count)
    if(NOT dll_count EQUAL 1)
        message(FATAL_ERROR "Expected one x86 runtime DLL matching ${runtime} under ${redist_dir}, found ${dll_count}")
    endif()
    check_windows7_imports("${dll_paths}")
endforeach()
