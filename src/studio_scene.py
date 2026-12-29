"""Nabu primitive scene builder. Arguments are data, never executable input."""
import bpy
import sys

shape, color, output = sys.argv[sys.argv.index("--") + 1:]
bpy.ops.wm.read_factory_settings(use_empty=True)
create = {
    "cube": bpy.ops.mesh.primitive_cube_add,
    "sphere": bpy.ops.mesh.primitive_uv_sphere_add,
    "torus": bpy.ops.mesh.primitive_torus_add,
    "cone": bpy.ops.mesh.primitive_cone_add,
    "cylinder": bpy.ops.mesh.primitive_cylinder_add,
}
create[shape]()
obj = bpy.context.active_object
obj.name = "Nabu " + shape.title()
def linear(i):
    c = int(color[i:i + 2], 16) / 255
    return c / 12.92 if c <= .04045 else ((c + .055) / 1.055) ** 2.4
rgba = tuple(linear(i) for i in (1, 3, 5)) + (1.0,)
material = bpy.data.materials.new("Nabu " + color)
material.use_nodes = True
material.diffuse_color = rgba
material.node_tree.nodes.get("Principled BSDF").inputs["Base Color"].default_value = rgba
obj.data.materials.append(material)
if shape in ("torus", "sphere"):
    bpy.ops.object.shade_smooth()
if bpy.ops.wm.save_as_mainfile(filepath=output, compress=False) != {"FINISHED"}:
    raise RuntimeError("Scene save did not finish")
