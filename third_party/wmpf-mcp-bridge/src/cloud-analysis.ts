import ts from "typescript";

export interface CloudReference {
  type: "function" | "database" | "storage";
  name: string;
  url: string;
  line: number;
  params: string[];
  operations: string[];
}

function propertyName(node: ts.Node | undefined): string | undefined {
  return node && (ts.isIdentifier(node) || ts.isStringLiteralLike(node) || ts.isNumericLiteral(node)) ? node.text : undefined;
}

function objectFields(node: ts.Node | undefined, prefix = "", depth = 0): string[] {
  if (!node || !ts.isObjectLiteralExpression(node) || depth > 5) return [];
  return node.properties.flatMap(property => {
    const key = propertyName(property.name);
    if (!key) return [];
    const field = prefix ? `${prefix}.${key}` : key;
    return [field, ...(ts.isPropertyAssignment(property) ? objectFields(property.initializer, field, depth + 1) : [])];
  });
}

export function cloudReferences(source: string, url: string): CloudReference[] {
  const tree = ts.createSourceFile(url || "app.js", source, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
  const references: CloudReference[] = [];
  const dbMethods = new Set(["add", "get", "update", "remove", "count", "aggregate", "doc", "where", "orderBy", "limit", "skip"]);
  function visit(node: ts.Node): void {
    if (references.length >= 1000) return;
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression)) {
      const method = node.expression.name.text;
      let type: CloudReference["type"] | undefined;
      let name: string | undefined;
      let params: string[] = [];
      const operations: string[] = [];
      if (method === "callFunction" && node.arguments[0] && ts.isObjectLiteralExpression(node.arguments[0])) {
        const properties = node.arguments[0].properties;
        const named = properties.find(p => propertyName(p.name) === "name");
        if (named && ts.isPropertyAssignment(named) && ts.isStringLiteralLike(named.initializer)) {
          type = "function";
          name = named.initializer.text;
          const data = properties.find(p => propertyName(p.name) === "data");
          params = data && ts.isPropertyAssignment(data) ? objectFields(data.initializer) : [];
        }
      } else if (method === "collection" && node.arguments[0] && ts.isStringLiteralLike(node.arguments[0])) {
        type = "database";
        name = node.arguments[0].text;
        let parent: ts.Node = node.parent;
        while (ts.isPropertyAccessExpression(parent) || ts.isCallExpression(parent)) {
          if (ts.isPropertyAccessExpression(parent) && dbMethods.has(parent.name.text)) operations.push(parent.name.text);
          parent = parent.parent;
        }
      } else if (["uploadFile", "downloadFile", "deleteFile", "getTempFileURL"].includes(method) && ((ts.isPropertyAccessExpression(node.expression.expression) && node.expression.expression.name.text === "cloud") || (ts.isIdentifier(node.expression.expression) && node.expression.expression.text === "cloud"))) {
        type = "storage";
        name = method;
        params = objectFields(node.arguments[0]);
      }
      if (type && name) references.push({ type, name, url, line: tree.getLineAndCharacterOfPosition(node.getStart(tree)).line + 1, params, operations: [...new Set(operations)] });
    }
    ts.forEachChild(node, visit);
  }
  visit(tree);
  return references.sort((a, b) => a.line - b.line);
}

export function summarizeCloudReferences(references: CloudReference[]) {
  const grouped = new Map<string, { type: string; name: string; count: number; params: string[]; operations: string[]; locations: { url: string; line: number }[] }>();
  for (const reference of references) {
    const key = `${reference.type}:${reference.name}`;
    const group = grouped.get(key) || { type: reference.type, name: reference.name, count: 0, params: [], operations: [], locations: [] };
    group.count++;
    group.params = [...new Set([...group.params, ...reference.params])];
    group.operations = [...new Set([...group.operations, ...reference.operations])];
    if (group.locations.length < 100) group.locations.push({ url: reference.url, line: reference.line });
    grouped.set(key, group);
  }
  return [...grouped.values()];
}
