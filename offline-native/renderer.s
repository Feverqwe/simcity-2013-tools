.intel_syntax noprefix
.text

# The raw loopback recorder can capture the original presence request.
.ifndef TRACE_LOOPBACK
    .set MOCK_PRESENCE, 1
.endif

# The game ships this exact x86 renderer runtime beside SimCity.exe.
# Forward every notification to its original initializer, then patch the
# already-loaded game only on a successful process attach.
renderer_entry:
    push ebp
    mov ebp, esp
    push ebx
    mov ebx, [ebp + 8]
    lea eax, [ebx + 0x1bec0d]
    push dword ptr [ebp + 16]
    push dword ptr [ebp + 12]
    push ebx
    call eax
    test eax, eax
    jz forward_result
    cmp dword ptr [ebp + 12], 1
    jne forward_result
    call apply_offline
forward_result:
    pop ebx
    pop ebp
    ret 12

apply_offline:
    push ebp
    mov ebp, esp
.ifdef TRACE_LOOPBACK
    sub esp, 36
.else
    sub esp, 32
.endif
    push esi
    push edi
    call position
position:
    pop edi
    push 0
    call dword ptr [ebx + 0x1118]   # GetModuleHandleA
    test eax, eax
    jz unrelated_image
    mov esi, eax
    cmp word ptr [esi], 0x5a4d
    jne unrelated_image
    mov eax, [esi + 0x3c]
    cmp eax, 0x1000
    ja unrelated_image
    cmp dword ptr [esi + eax], 0x00004550
    jne unrelated_image
    cmp dword ptr [esi + eax + 8], 0x69ebfe4d
    jne unrelated_image
    cmp dword ptr [esi + eax + 80], 0x00c6e000
    jne unrelated_image

    lea edx, [edi + guards_offset]
guard_next:
    mov eax, [edx]
    test eax, eax
    jz resolve_protection
    mov ecx, [edx + 4]
    push esi
    push edi
    lea esi, [esi + eax]
    lea edi, [edx + 8]
    cld
    repe cmpsb
    pop edi
    pop esi
    jne cannot_apply
    add edx, 8
    add edx, [edx - 4]
    jmp guard_next

resolve_protection:
    lea eax, [edi + kernel32_name_offset]
    push eax
    call dword ptr [ebx + 0x1118]
    test eax, eax
    jz cannot_apply
    mov [ebp - 4], eax
    lea eax, [edi + protect_name_offset]
    push eax
    push dword ptr [ebp - 4]
    call dword ptr [ebx + 0x112c]   # GetProcAddress
    test eax, eax
    jz cannot_apply
    mov [ebp - 8], eax
    lea eax, [edi + flush_name_offset]
    push eax
    push dword ptr [ebp - 4]
    call dword ptr [ebx + 0x112c]
    test eax, eax
    jz cannot_apply
    mov [ebp - 12], eax
    mov dword ptr [ebp - 16], 0      # successfully made writable
    mov dword ptr [ebp - 20], 0      # final result
protect_next:
    mov ecx, [ebp - 16]
.ifdef TRACE_LOOPBACK
    cmp ecx, 4
.else
    cmp ecx, 3
.endif
    je write_edits
    mov eax, [edi + ecx * 4 + pages_offset]
    add eax, esi
    neg ecx
    lea ecx, [ebp + ecx * 4 - 24]
    push ecx
    push 0x40
    push 0x1000
    push eax
    call dword ptr [ebp - 8]
    test eax, eax
    jz restore_pages
    inc dword ptr [ebp - 16]
    jmp protect_next

write_edits:
    lea edx, [edi + edits_offset]
write_next:
    mov eax, [edx]
    test eax, eax
.ifdef TRACE_LOOPBACK
    jz write_trace_call
.else
    jz flush_cache
.endif
    mov ecx, [edx + 4]
    push esi
    push edi
    lea edi, [esi + eax]
    lea esi, [edx + 8]
    cld
    rep movsb
    pop edi
    pop esi
    add edx, 8
    add edx, [edx - 4]
    jmp write_next
.ifdef TRACE_LOOPBACK
write_trace_call:
    lea edx, [esi + 0x768b2d]
    lea eax, [edi + trace_connect_offset]
    sub eax, edx
    sub eax, 5
    mov byte ptr [edx], 0xe8
    mov dword ptr [edx + 1], eax
    mov byte ptr [edx + 5], 0x90
.endif
flush_cache:
    call dword ptr [ebx + 0x1198]   # GetCurrentProcess
    push 0
    push 0
    push eax
    call dword ptr [ebp - 12]
    mov [ebp - 20], eax
restore_pages:
    mov ecx, [ebp - 16]
    test ecx, ecx
    jz restored
    dec ecx
    mov [ebp - 16], ecx
    mov eax, [edi + ecx * 4 + pages_offset]
    add eax, esi
    neg ecx
    lea edx, [ebp - 4]              # unused old protection output
    push edx
    push dword ptr [ebp + ecx * 4 - 24]
    push 0x1000
    push eax
    call dword ptr [ebp - 8]
    test eax, eax
    jnz restore_pages
    mov dword ptr [ebp - 20], 0
    jmp restore_pages
restored:
    mov eax, [ebp - 20]
.ifdef MOCK_PRESENCE
    test eax, eax
    jz apply_done
    lea edx, [edi + presence_edit_offset]
    call apply_runtime_edit
    test eax, eax
    jz apply_done
    lea edx, [edi + offline_status_edit_offset]
    call apply_runtime_edit
.endif
    jmp apply_done
cannot_apply:
    xor eax, eax
    jmp apply_done
unrelated_image:
    mov eax, 1
apply_done:
    pop edi
    pop esi
    mov esp, ebp
    pop ebp
    ret

.ifdef MOCK_PRESENCE
# The guarded routines can still be packed when the renderer loads.
# Each descriptor stores the function RVA, readable snapshot size, epilogue
# offset, the lengths of both guards, and the edit offset and length.
apply_runtime_edit:
    push edx
    sub esp, 0x220
    lea eax, [edi + kernel32_name_offset]
    push eax
    call dword ptr [ebx + 0x1118]
    test eax, eax
    jz runtime_discard_snapshot
    lea ecx, [edi + read_process_memory_offset]
    push ecx
    push eax
    call dword ptr [ebx + 0x112c]
    test eax, eax
    jz runtime_discard_snapshot

    mov edx, [esp + 0x220]
    mov ecx, esp
    push 0
    push dword ptr [edx + 4]
    push ecx
    mov ecx, [edx]
    add ecx, esi
    push ecx
    push -1
    call eax
    test eax, eax
    jz runtime_discard_snapshot

    mov edx, [esp + 0x220]
    push esi
    push edi
    lea esi, [esp + 8]
    lea edi, [edx + 28]
    mov ecx, [edx + 12]
    cld
    repe cmpsb
    jne runtime_guard_compared
    lea esi, [esp + 8]
    add esi, [edx + 8]
    mov ecx, [edx + 16]
    repe cmpsb
runtime_guard_compared:
    pop edi
    pop esi
    lea esp, [esp + 0x220]
    jne runtime_edit_skipped

    mov edx, [esp]
    mov ecx, [edx]
    add ecx, [edx + 20]
    add ecx, esi
    lea eax, [ebp - 24]
    push eax
    push 0x40
    push dword ptr [edx + 24]
    push ecx
    call dword ptr [ebp - 8]
    test eax, eax
    jz runtime_edit_skipped

    mov edx, [esp]
    mov eax, [edx]
    add eax, [edx + 20]
    add eax, esi
    push edi
    push esi
    mov edi, eax
    lea esi, [edx + 28]
    add esi, [edx + 12]
    add esi, [edx + 16]
    mov ecx, [edx + 24]
    rep movsb
    pop esi
    pop edi

    call dword ptr [ebx + 0x1198]
    mov edx, [esp]
    mov ecx, [edx]
    add ecx, [edx + 20]
    add ecx, esi
    push dword ptr [edx + 24]
    push ecx
    push eax
    call dword ptr [ebp - 12]
    mov [ebp - 20], eax

    mov edx, [esp]
    mov ecx, [edx]
    add ecx, [edx + 20]
    add ecx, esi
    lea eax, [ebp - 4]
    push eax
    push dword ptr [ebp - 24]
    push dword ptr [edx + 24]
    push ecx
    call dword ptr [ebp - 8]
    test eax, eax
    jz runtime_edit_done
    mov eax, [ebp - 20]
runtime_edit_done:
    add esp, 4
    ret
runtime_discard_snapshot:
    add esp, 0x220
runtime_edit_skipped:
    add esp, 4
    mov eax, 1
    ret

read_process_memory: .asciz "ReadProcessMemory"
.set read_process_memory_offset, read_process_memory - position

# Preserve the original user-ID comparison for the presence request.
presence_edit:
    .long 0x74dde0, 0x1b6 + presence_end - presence_leave, 0x1b6
    .long presence_leave - presence_entry, presence_end - presence_leave, 0x51
    .long presence_replacement_end - presence_end
presence_entry:
    .byte 0x64, 0xa1, 0x00, 0x00, 0x00, 0x00, 0x6a, 0xff, 0x68, 0xdb, 0x76, 0xc5, 0x00, 0x50, 0x64, 0x89, 0x25, 0x00, 0x00, 0x00, 0x00, 0x81, 0xec, 0xa8, 0x01, 0x00, 0x00, 0x56, 0x8b, 0xb4, 0x24, 0xbc, 0x01, 0x00, 0x00, 0x57, 0x8b, 0xbc, 0x24, 0xc4, 0x01, 0x00, 0x00, 0x8b, 0xc6, 0x0b, 0xc7, 0x0f, 0x84, 0x5c, 0x01, 0x00, 0x00, 0x8b, 0x81, 0x60, 0x02, 0x00, 0x00, 0x8b, 0x91, 0x64, 0x02, 0x00, 0x00, 0x3b, 0xf0, 0x0f, 0x85, 0x48, 0x01, 0x00, 0x00, 0x3b, 0xfa, 0x0f, 0x85, 0x40, 0x01, 0x00, 0x00, 0x51, 0x6a, 0x02, 0xe8, 0x57, 0x2a, 0xff, 0xff
presence_leave:
    .byte 0x8b, 0x8c, 0x24, 0xb0, 0x01, 0x00, 0x00, 0x5f, 0x5e, 0x64, 0x89, 0x0d, 0x00, 0x00, 0x00, 0x00, 0x81, 0xc4, 0xb4, 0x01, 0x00, 0x00, 0xc2, 0x18, 0x00
presence_end:
    # Return success through the checked epilogue.
    .byte 0x31, 0xc0, 0xe9, 0x5e, 0x01, 0x00, 0x00, 0x90
presence_replacement_end:
.set presence_edit_offset, presence_edit - position

# After the original output-pointer and SDK checks, return disconnected.
offline_status_edit:
    .long 0x749740, 0x113 + offline_status_end - offline_status_leave, 0x113
    .long offline_status_leave - offline_status_entry, offline_status_end - offline_status_leave, 0x5f
    .long offline_status_replacement_end - offline_status_end
offline_status_entry:
    .byte 0x64, 0xa1, 0x00, 0x00, 0x00, 0x00, 0x6a, 0xff, 0x68, 0xbb, 0x6f, 0xc5, 0x00, 0x50, 0x64, 0x89
    .byte 0x25, 0x00, 0x00, 0x00, 0x00, 0x81, 0xec, 0x30, 0x01, 0x00, 0x00, 0x56, 0x57, 0x8b, 0xbc, 0x24
    .byte 0x48, 0x01, 0x00, 0x00, 0x8b, 0xf1, 0x85, 0xff, 0x75, 0x22, 0x68, 0x0e, 0x03, 0x00, 0x00, 0x68
    .byte 0x00, 0x57, 0xd8, 0x00, 0x68, 0x04, 0x00, 0x00, 0xa2, 0xe8, 0xc2, 0x59, 0xff, 0xff, 0x83, 0xc4
    .byte 0x04, 0x50, 0x68, 0x04, 0x00, 0x00, 0xa2, 0xe9, 0xbf, 0x00, 0x00, 0x00, 0x8d, 0x8e, 0x00, 0x01
    .byte 0x00, 0x00, 0xe8, 0x89, 0xf0, 0x01, 0x00, 0x84, 0xc0, 0x0f, 0x84, 0x8f, 0x00, 0x00, 0x00, 0x8b
    .byte 0x86, 0x74, 0x02, 0x00, 0x00, 0x05, 0xfc, 0x00, 0x00, 0x00
offline_status_leave:
    .byte 0x8b, 0x8c, 0x24, 0x38, 0x01, 0x00, 0x00, 0x5f, 0x5e, 0x64, 0x89, 0x0d, 0x00, 0x00, 0x00, 0x00
    .byte 0x81, 0xc4, 0x3c, 0x01, 0x00, 0x00, 0xc2, 0x04, 0x00
offline_status_end:
    # mov byte ptr [edi], 0; xor eax, eax; jmp the checked epilogue; nop.
    .byte 0xc6, 0x07, 0x00, 0x31, 0xc0, 0xe9, 0xaa, 0x00, 0x00, 0x00, 0x90
offline_status_replacement_end:
.set offline_status_edit_offset, offline_status_edit - position
.endif

.ifdef TRACE_LOOPBACK
# The original call site already pushed connect's three stdcall arguments.
# Copy only the expected IPv4 endpoint and keep the caller's address intact.
trace_connect:
    push ebp
    mov ebp, esp
    sub esp, 16
    mov eax, [ebp + 12]
    test eax, eax
    jz trace_call
    cmp dword ptr [ebp + 16], 16
    jne trace_call
    cmp dword ptr [eax], 0x900c0002   # AF_INET, port 3216
    jne trace_call
    cmp dword ptr [eax + 4], 0x0100007f
    jne trace_call
    mov dword ptr [ebp - 16], 0xd3a80002   # port 43219
    mov dword ptr [ebp - 12], 0x0100007f
    mov dword ptr [ebp - 8], 0
    mov dword ptr [ebp - 4], 0
    lea eax, [ebp - 16]
trace_call:
    push dword ptr [ebp + 16]
    push eax
    push dword ptr [ebp + 8]
    call dword ptr [0xcee81c]
    mov esp, ebp
    pop ebp
    ret 12
.set trace_connect_offset, trace_connect - position
.endif

kernel32_name: .asciz "kernel32.dll"
protect_name: .asciz "VirtualProtect"
flush_name: .asciz "FlushInstructionCache"
pages: .long 0x560000, 0x4ea000, 0x52a000
.ifdef TRACE_LOOPBACK
    .long 0x768000
.endif

guards:
    .long 0x560440, 22
    .byte 0x8b, 0x96, 0xac, 0xfe, 0xff, 0xff, 0x6a, 0x1c, 0x8d, 0x8e, 0xcc, 0xfe, 0xff, 0xff, 0x51, 0x52, 0xff, 0x15, 0x1c, 0xe8, 0xce, 0
    .long 0x560460, 12
    .byte 0x3d, 0x33, 0x27, 0, 0, 0x74, 0x10, 0x3d, 0x34, 0x27, 0, 0
    .long 0x560213, 27
    .byte 0x53, 0x6a, 0x1c, 0x51, 0x6a, 0, 0x50, 0x8b, 0x86, 0xac, 0xfe, 0xff, 0xff, 0x52, 0x50, 0xff, 0x15, 0x38, 0xe8, 0xce, 0, 0x8b, 0xd8, 0x85, 0xdb, 0x7d, 0x21
    .long 0x560243, 19
    .byte 0x8b, 0x97, 0xdc, 0, 0, 0, 0x50, 0x8b, 0xce, 0xff, 0xd2, 0x5f, 0x8b, 0xc3, 0x5b, 0x5e, 0xc2, 0x10, 0
    .long 0x4eac90, 15
    .byte 0x8b, 0x44, 0x24, 4, 0x50, 0xff, 0x15, 0x0c, 0xe8, 0xce, 0, 0x85, 0xc0, 0x74, 8
    .long 0x52a47b, 14
    .byte 0xff, 0x15, 0xdc, 0xe7, 0xce, 0, 0x85, 0xc0, 0x0f, 0x95, 0xc0, 0xc2, 4, 0
    .long 0x768b2d, 10
    .byte 0xff, 0x15, 0x1c, 0xe8, 0xce, 0, 0x85, 0xc0, 0x75, 0x4e
    .long 0

edits:
    .long 0x560440, 8
    .byte 0xb8, 0x4d, 0x27, 0, 0, 0xeb, 0x19, 0x90
    .long 0x560213, 27
    .byte 0x53, 0x83, 0xcb, 0xff, 0x57, 0x8b, 0xbe, 0xa4, 0xfe, 0xff, 0xff, 0x81, 0xc6, 0xa4, 0xfe, 0xff, 0xff, 0x6a, 0, 0xb8, 0x4d, 0x27, 0, 0, 0xeb, 0x16, 0x90
    .long 0x4eac90, 4
    .byte 0x83, 0xc8, 0xff, 0xc3
    .long 0x52a47b, 6
    .byte 0x83, 0xc4, 0x0c, 0x33, 0xc0, 0x90
    .long 0

.set guards_offset, guards - position
.set kernel32_name_offset, kernel32_name - position
.set protect_name_offset, protect_name - position
.set flush_name_offset, flush_name - position
.set pages_offset, pages - position
.set edits_offset, edits - position
