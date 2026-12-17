const std = @import("std");

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});
    _ = b.addModule("paku", .{
        .root_source_file = b.path("paku.zig"),
        .target = target,
        .optimize = optimize,
    });
    const lib = b.addLibrary(.{
        .name = "paku",
        .linkage = .static,
        .root_module = b.createModule(.{
            .root_source_file = b.path("c.zig"),
            .target = target,
            .optimize = optimize,
            .pic = true,
            .strip = b.option(bool, "strip", "Strip debug symbols from the static library"),
        }),
    });
    lib.installHeader(b.path("paku.h"), "paku.h");
    b.installArtifact(lib);

    const wasm = b.addExecutable(.{
        .name = "paku",
        .root_module = b.createModule(.{
            .root_source_file = b.path("c.zig"),
            .target = b.resolveTargetQuery(.{ .cpu_arch = .wasm32, .os_tag = .freestanding }),
            .optimize = .ReleaseSmall,
        }),
    });
    wasm.entry = .disabled;
    wasm.root_module.export_symbol_names = &.{ "paku_index_len", "paku_open", "paku_at", "paku_read", "__heap_base" };
    const install_wasm = b.addInstallArtifact(wasm, .{});
    b.step("wasm", "Build the freestanding WebAssembly decoder").dependOn(&install_wasm.step);

    const check = b.addExecutable(.{
        .name = "test-paku",
        .root_module = b.createModule(.{
            .target = target,
            .optimize = optimize,
            .link_libc = true,
        }),
    });
    check.root_module.addCSourceFile(.{ .file = b.path("test.c"), .flags = &.{ "-std=c11", "-Wall", "-Wextra", "-Werror" } });
    check.root_module.linkLibrary(lib);
    b.step("check", "Compile the decoder and C conformance harness").dependOn(&check.step);
    const run = b.addRunArtifact(check);
    run.setCwd(b.path("."));
    b.step("test", "Run the C interface against Go's decoder vectors").dependOn(&run.step);
}
