package agent

// CommandsSchema is the JSON Schema (draft 2020-12) of cmd.batch's
// original parameters. Kept for API compatibility. Field values follow the
// component schemas from schema.components: a number, a boolean, an array
// of 2 to 4 numbers for vectors and quaternions (x, y, z, w), or a UUID
// string.
const CommandsSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "god3:schema/commands",
  "title": "cmd.batch",
  "type": "object",
  "required": ["world", "commands"],
  "additionalProperties": false,
  "properties": {
    "world": {"type": "string", "description": "edit:<doc>, ws:<id> or pie"},
    "label": {"type": "string", "maxLength": 200},
    "dry_run": {"type": "boolean"},
    "idempotency_key": {"type": "string", "maxLength": 200},
    "plan_token": {"type": "string", "maxLength": 64, "description": "from a dry run of the same batch; needed to delete more than 50 entities"},
    "preconditions": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["entity", "rev"],
        "additionalProperties": false,
        "properties": {
          "entity": {"type": "string", "format": "uuid"},
          "rev": {"type": "integer", "minimum": 0}
        }
      }
    },
    "commands": {
      "type": "array",
      "minItems": 1,
      "items": {"oneOf": [
        {"$ref": "#/$defs/spawn"}, {"$ref": "#/$defs/despawn"}, {"$ref": "#/$defs/set"},
        {"$ref": "#/$defs/add"}, {"$ref": "#/$defs/remove"}, {"$ref": "#/$defs/reparent"}
      ]}
    }
  },
  "$defs": {
    "uuid": {"type": "string", "format": "uuid"},
    "values": {"type": "object", "description": "field stable name -> value"},
    "spawn": {
      "type": "object", "required": ["op", "entity"], "additionalProperties": false,
      "properties": {
        "op": {"const": "spawn"},
        "entity": {"$ref": "#/$defs/uuid", "description": "client-supplied UUID of the new entity"},
        "parent": {"$ref": "#/$defs/uuid"},
        "name": {"type": "string", "maxLength": 128},
        "components": {"type": "object", "description": "component stable name -> values",
          "additionalProperties": {"$ref": "#/$defs/values"}}
      }
    },
    "despawn": {
      "type": "object", "required": ["op", "entity"], "additionalProperties": false,
      "description": "removes the entity and its whole subtree",
      "properties": {"op": {"const": "despawn"}, "entity": {"$ref": "#/$defs/uuid"}}
    },
    "set": {
      "type": "object", "required": ["op", "entity", "component", "field", "value"], "additionalProperties": false,
      "properties": {
        "op": {"const": "set"}, "entity": {"$ref": "#/$defs/uuid"},
        "component": {"type": "string"}, "field": {"type": "string"}, "value": {}
      }
    },
    "add": {
      "type": "object", "required": ["op", "entity", "component"], "additionalProperties": false,
      "properties": {
        "op": {"const": "add"}, "entity": {"$ref": "#/$defs/uuid"},
        "component": {"type": "string"}, "values": {"$ref": "#/$defs/values"}
      }
    },
    "remove": {
      "type": "object", "required": ["op", "entity", "component"], "additionalProperties": false,
      "properties": {"op": {"const": "remove"}, "entity": {"$ref": "#/$defs/uuid"}, "component": {"type": "string"}}
    },
    "reparent": {
      "type": "object", "required": ["op", "entity"], "additionalProperties": false,
      "description": "omit parent to make the entity a root",
      "properties": {
        "op": {"const": "reparent"}, "entity": {"$ref": "#/$defs/uuid"}, "parent": {"$ref": "#/$defs/uuid"},
        "keep_world": {"type": "boolean", "description": "keep the entity's world placement; a non-uniformly scaled, rotated parent gives a shear_residual warning"}
      }
    }
  }
}
`

// CommandsSchemaWithInstances is the JSON Schema (draft 2020-12) of cmd.batch's
// parameters, returned by schema.commands. Field values follow the
// component schemas from schema.components: a number, a boolean, an array
// of 2 to 4 numbers for vectors and quaternions (x, y, z, w), or a UUID
// string.
const CommandsSchemaWithInstances = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "god3:schema/commands",
  "title": "cmd.batch",
  "type": "object",
  "required": ["world", "commands"],
  "additionalProperties": false,
  "properties": {
    "world": {"type": "string", "description": "edit:<doc>, ws:<id> or pie"},
    "label": {"type": "string", "maxLength": 200},
    "dry_run": {"type": "boolean"},
    "idempotency_key": {"type": "string", "maxLength": 200},
    "plan_token": {"type": "string", "maxLength": 64, "description": "from a dry run of the same batch; needed to delete more than 50 entities"},
    "preconditions": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["entity", "rev"],
        "additionalProperties": false,
        "properties": {
          "entity": {"type": "string", "format": "uuid"},
          "rev": {"type": "integer", "minimum": 0}
        }
      }
    },
    "commands": {
      "type": "array",
      "minItems": 1,
      "items": {"oneOf": [
        {"$ref": "#/$defs/instance"}, {"$ref": "#/$defs/spawn"}, {"$ref": "#/$defs/despawn"}, {"$ref": "#/$defs/set"},
        {"$ref": "#/$defs/add"}, {"$ref": "#/$defs/remove"}, {"$ref": "#/$defs/reparent"}
      ]}
    }
  },
  "$defs": {
    "uuid": {"type": "string", "format": "uuid"},
    "values": {"type": "object", "description": "field stable name -> value"},
    "instance": {
      "type": "object", "required": ["op", "entity", "prefab"], "additionalProperties": false,
      "properties": {
        "op": {"const": "instance"},
        "entity": {"$ref": "#/$defs/uuid", "description": "UUID of the new root"},
        "parent": {"$ref": "#/$defs/uuid"},
        "prefab": {"$ref": "#/$defs/uuid", "description": "Prefab asset GUID"},
        "overrides": {"type": "array", "items": {
          "type": "object", "required": ["entity", "component", "field", "value"], "additionalProperties": false,
          "properties": {
            "entity": {"$ref": "#/$defs/uuid", "description": "Entity ID inside the prefab"},
            "component": {"type": "string"}, "field": {"type": "string"}, "value": {}
          }
        }}
      }
    },
    "spawn": {
      "type": "object", "required": ["op", "entity"], "additionalProperties": false,
      "properties": {
        "op": {"const": "spawn"},
        "entity": {"$ref": "#/$defs/uuid", "description": "client-supplied UUID of the new entity"},
        "parent": {"$ref": "#/$defs/uuid"},
        "name": {"type": "string", "maxLength": 128},
        "components": {"type": "object", "description": "component stable name -> values",
          "additionalProperties": {"$ref": "#/$defs/values"}}
      }
    },
    "despawn": {
      "type": "object", "required": ["op", "entity"], "additionalProperties": false,
      "description": "removes the entity and its whole subtree",
      "properties": {"op": {"const": "despawn"}, "entity": {"$ref": "#/$defs/uuid"}}
    },
    "set": {
      "type": "object", "required": ["op", "entity", "component", "field", "value"], "additionalProperties": false,
      "properties": {
        "op": {"const": "set"}, "entity": {"$ref": "#/$defs/uuid"},
        "component": {"type": "string"}, "field": {"type": "string"}, "value": {}
      }
    },
    "add": {
      "type": "object", "required": ["op", "entity", "component"], "additionalProperties": false,
      "properties": {
        "op": {"const": "add"}, "entity": {"$ref": "#/$defs/uuid"},
        "component": {"type": "string"}, "values": {"$ref": "#/$defs/values"}
      }
    },
    "remove": {
      "type": "object", "required": ["op", "entity", "component"], "additionalProperties": false,
      "properties": {"op": {"const": "remove"}, "entity": {"$ref": "#/$defs/uuid"}, "component": {"type": "string"}}
    },
    "reparent": {
      "type": "object", "required": ["op", "entity"], "additionalProperties": false,
      "description": "omit parent to make the entity a root",
      "properties": {
        "op": {"const": "reparent"}, "entity": {"$ref": "#/$defs/uuid"}, "parent": {"$ref": "#/$defs/uuid"},
        "keep_world": {"type": "boolean", "description": "keep the entity's world placement; a non-uniformly scaled, rotated parent gives a shear_residual warning"}
      }
    }
  }
}
`
