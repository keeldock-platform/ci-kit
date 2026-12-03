'use strict';
// Parse source as data with the provisioned compiler; never evaluate source modules or config.
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const { builtinModules } = require('node:module');
const fileRead = new RegExp(String.raw`(?:^|\.)(?:` + [
  'readFileSync', 'readFile', 'createReadStream', 'open', 'openSync', 'readdir',
  'readdirSync', 'readJson', 'readJsonFile', 'read', 'readv', 'readSync', 'readvSync',
  'readLines', 'readableWebStream',
].join('|') + ')$');

function extract(request) {
  const bytes = fs.readFileSync(request.compiler);
  if (crypto.createHash('sha256').update(bytes).digest('hex') !== request.compilerHash) {
    throw new Error('source parser identity mismatch');
  }
  const ts = require(request.compiler);
  const root = path.resolve(request.root);
  const sources = new Map(Object.entries(request.files).map(([name, text]) =>
    [path.join(root, name), text]));
  const packages = new Map();
  const external = new Set(builtinModules.flatMap(name => [name, `node:${name}`]));
  for (const [name, text] of sources) {
    if (path.basename(name) !== 'package.json') continue;
    const pkg = JSON.parse(text);
    if (pkg.name) packages.set(pkg.name, path.dirname(name));
    for (const group of ['dependencies', 'devDependencies', 'peerDependencies',
      'optionalDependencies']) {
      for (const dependency of Object.keys(pkg[group] || {})) external.add(dependency);
    }
  }
  const virtual = name => {
    const normalized = path.resolve(name);
    const marker = `${path.sep}node_modules${path.sep}`;
    const index = normalized.lastIndexOf(marker);
    if (index < 0) return normalized;
    const suffix = normalized.slice(index + marker.length).split(path.sep);
    const count = suffix[0].startsWith('@') ? 2 : 1;
    const home = packages.get(suffix.slice(0, count).join('/'));
    return home ? path.join(home, ...suffix.slice(count)) : normalized;
  };
  const directories = sourceDirectories(sources, root);
  const host = {
    fileExists: name => sources.has(virtual(name)),
    readFile: name => sources.get(virtual(name)),
    directoryExists: name => path.basename(name) === 'node_modules'
      || (path.basename(path.dirname(name)) === 'node_modules'
        && path.basename(name).startsWith('@'))
      || directories.has(virtual(name)),
    getDirectories: () => [],
    getCurrentDirectory: () => root,
    realpath: virtual,
    useCaseSensitiveFileNames: true,
  };
  const options = { allowJs: true, noLib: true, noEmit: true, resolveJsonModule: true,
    module: ts.ModuleKind.NodeNext, moduleResolution: ts.ModuleResolutionKind.NodeNext };
  const configurationIssues = [];
  const optionsFor = configurationOptions(ts, sources, root, host,
    { base: options, issues: configurationIssues });
  const files = [...sources.keys()].filter(name => /\.[cm]?[jt]sx?$/.test(name));
  const compilerHost = { ...host, getDefaultLibFileName: () => '', writeFile: () => {},
    useCaseSensitiveFileNames: () => true,
    getCanonicalFileName: name => virtual(name), getNewLine: () => '\n',
    getSourceFile: (name, version) => {
      const text = host.readFile(name);
      return text === undefined ? undefined
        : ts.createSourceFile(virtual(name), text, version, true);
    }, resolveModuleNames: (names, containing) => names.map(spec =>
      ts.resolveModuleName(spec, containing, optionsFor(containing), host).resolvedModule) };
  const program = ts.createProgram(files, options, compilerHost);
  const checker = program.getTypeChecker();
  const facts = [];
  const unknown = [];
  const relative = name => path.relative(root, virtual(name)).split(path.sep).join('/');
  const emit = (source, input, kind) => {
    const name = relative(input);
    if (name.startsWith('../') || path.isAbsolute(name)) {
      unknown.push({ source, reason: 'external source input' });
    } else facts.push({ source, input: name, kind });
  };
  const issue = (source, reason) => unknown.push({ source, reason });
  for (const source of program.getSourceFiles()) {
    const name = relative(source.fileName);
    if (!sources.has(source.fileName)) continue;
    if (source.parseDiagnostics.length) issue(name, 'source syntax not resolved');
    visitFile({ ts, source, program, checker, options: optionsFor(source.fileName),
      host, packages, external, emit, issue, name });
  }
  return { facts: unique(facts), unknown: unique([...unknown, ...configurationIssues]) };
}

function unique(items) {
  return [...new Map(items.map(item => [JSON.stringify(item), item])).values()];
}

function sourceDirectories(sources, root) {
  const directories = new Set();
  for (const file of sources.keys()) {
    let directory = path.dirname(file);
    while (directory.startsWith(root)) {
      directories.add(directory);
      const parent = path.dirname(directory);
      if (parent === directory) break;
      directory = parent;
    }
  }
  return directories;
}

function configurationOptions(ts, sources, root, host, settings) {
  const { base, issues } = settings;
  const configurations = new Map();
  return file => {
    let directory = path.dirname(file);
    while (directory.startsWith(root)) {
      const config = path.join(directory, 'tsconfig.json');
      if (sources.has(config)) {
        if (!configurations.has(config)) {
          const parsed = ts.readConfigFile(config, host.readFile);
          const result = ts.parseJsonConfigFileContent(parsed.config || {},
            { ...host, readDirectory: () => [] }, directory);
          if (parsed.error || result.errors.some(error => ![18002, 18003].includes(error.code))) {
            issues.push({ source: path.relative(root, config),
              reason: 'TypeScript configuration is not resolved' });
          }
          configurations.set(config, { ...base, ...result.options, noEmit: true });
        }
        return configurations.get(config);
      }
      const parent = path.dirname(directory);
      if (parent === directory) break;
      directory = parent;
    }
    return base;
  };
}

function visitFile(state) {
  const { ts, source, program, checker, options, host, packages, external,
    emit, issue, name } = state;
  const symbols = new Map();
  const resolveImport = importResolver(state);
  const value = literalValues(state, symbols);
  const visit = node => {
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name)) {
      const resolved = value(node.initializer);
      if (resolved !== undefined) symbols.set(checker.getSymbolAtLocation(node.name), resolved);
    }
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier) {
      resolveImport(node.moduleSpecifier, node.moduleSpecifier.text);
    }
    if (ts.isCallExpression(node)) {
      const callee = node.expression.getText(source);
      const operation = nodeOperation(state, node.expression);
      if (callee === 'require' || node.expression.kind === ts.SyntaxKind.ImportKeyword) {
        const spec = value(node.arguments[0]);
        const shadowed = callee === 'require' && checker.getSymbolAtLocation(node.expression);
        if (!node.arguments[0] || !ts.isStringLiteralLike(node.arguments[0])
          || spec === undefined || shadowed) {
          issue(name, 'dynamic module input');
        }
        if (spec !== undefined && !shadowed) resolveImport(node.arguments[0], spec);
      }
      if (fileRead.test(operation?.member || callee)) {
        const input = value(node.arguments[0]);
        if (!['fs', 'fs/promises'].includes(operation?.module)
          || input === undefined || !path.isAbsolute(input)) issue(name, 'dynamic file input');
        else emit(name, input, operation.member.endsWith('readdirSync')
          ? 'directory-read' : 'path-read');
      }
      if (['eval', 'Function', 'createRequire'].includes(callee)
        || operation?.module === 'vm'
        || (operation?.module === 'module' && operation.member === 'createRequire')) {
        issue(name, 'dynamic source execution');
      }
      if (ts.isPropertyAccessExpression(node.expression)
        && ['require', 'constructor'].includes(node.expression.name.text)) {
        issue(name, 'unclassified module loader');
      }
    }
    classifyFilesystemReference(state, node);
    if (ts.isPropertyAccessExpression(node) && node.expression.getText(source) === 'process.env') {
      issue(name, `environment input: ${node.name.text}`);
    }
    if (ts.isPropertyAccessExpression(node) && node.getText(source) === 'process.env') {
      issue(name, 'environment object input');
    }
    if (ts.isElementAccessExpression(node) && node.expression.getText(source) === 'process'
      && value(node.argumentExpression) === 'env') issue(name, 'environment object input');
    if (ts.isNewExpression(node) && node.expression.getText(source) === 'Function') {
      issue(name, 'dynamic source execution');
    }
    if (ts.isIdentifier(node) && node.text === 'require'
      && !(ts.isCallExpression(node.parent) && node.parent.expression === node)) {
      issue(name, 'aliased module loader');
    }
    if (ts.isBinaryExpression(node) && node.operatorToken.kind >= ts.SyntaxKind.FirstAssignment
      && node.operatorToken.kind <= ts.SyntaxKind.LastAssignment) {
      symbols.delete(checker.getSymbolAtLocation(node.left));
      if (ts.isPropertyAccessExpression(node.left) && nodeOperation(state, node.left)) {
        issue(name, 'mutable input API requires classification');
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
}

function classifyFilesystemReference(state, node) {
  const { ts, issue, name } = state;
  // Capabilities can escape through aliases, destructuring or reflective loaders.
  // Without a complete proof, neither their roots nor computed access may narrow CI.
  if (ts.isIdentifier(node) && ['process', 'globalThis', 'module'].includes(node.text)) {
    issue(name, 'runtime capability root is unclassified');
  }
  if (ts.isElementAccessExpression(node)) {
    issue(name, 'computed member access is unclassified');
  }
  if (ts.isIdentifier(node)) {
    const operation = nodeOperation(state, node);
    if (['fs', 'fs/promises', 'module', 'process'].includes(operation?.module)
      && !(ts.isPropertyAccessExpression(node.parent) && node.parent.expression === node)
      && !(ts.isCallExpression(node.parent) && node.parent.expression === node)) {
      issue(name, 'filesystem API reference requires classification');
    }
  }
  if (ts.isPropertyAccessExpression(node) || ts.isElementAccessExpression(node)) {
    const operation = nodeOperation(state, node);
    if (['fs', 'fs/promises'].includes(operation?.module)
      && (!fileRead.test(operation.member) || /(?:^|\.)(?:open|openSync)$/.test(operation.member))) {
      issue(name, 'filesystem API requires classification');
    }
  }
}

function importResolver(state) {
  const { ts, source, program, checker, options, host, packages, external,
    emit, issue, name } = state;
  return (node, spec) => {
    if (['fs', 'fs/promises', 'module', 'process'].includes(spec.replace(/^node:/, ''))) {
      issue(name, 'filesystem module requires conservative input classification');
    }
    const resolution = ts.resolveModuleName(spec, source.fileName, options, host).resolvedModule;
    if (!resolution) {
      if (spec.startsWith('.')) {
        const literal = path.resolve(path.dirname(source.fileName), spec);
        if (host.fileExists(literal)) {
          emit(name, literal, 'module-data');
          return;
        }
      }
      const pkg = spec.startsWith('@') ? spec.split('/').slice(0, 2).join('/') : spec.split('/')[0];
      if (spec.startsWith('.') || spec.startsWith('/') || packages.has(pkg) || !external.has(pkg)) {
        issue(name, `unresolved import: ${spec}`);
      }
      return;
    }
    emit(name, resolution.resolvedFileName, 'module-entry');
    const moduleSource = program.getSourceFile(host.realpath(resolution.resolvedFileName));
    const symbol = checker.getSymbolAtLocation(node);
    let entries = [];
    if (symbol) entries = checker.getExportsOfModule(symbol);
    if (moduleSource?.symbol) entries = checker.getExportsOfModule(moduleSource.symbol);
    const parent = node.parent;
    const bindings = parent.importClause?.namedBindings || parent.exportClause;
    let names = bindings?.elements?.map(item => (item.propertyName || item.name).text);
    if (parent.importClause?.name) names = [...(names || []), 'default'];
    if (names?.length) entries = entries.filter(item => names.includes(item.name));
    for (const item of entries) {
      const target = item.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(item) : item;
      for (const declaration of target.declarations || []) {
        emit(name, declaration.getSourceFile().fileName, 'module-export');
      }
    }
  };
}

function literalValues(state, symbols) {
  const { ts, source } = state;
  const value = node => {
    if (!node) return undefined;
    if (ts.isStringLiteralLike(node)) return node.text;
    if (ts.isIdentifier(node)) {
      const symbol = state.checker.getSymbolAtLocation(node);
      if (node.text === '__dirname' && !symbol) return path.dirname(source.fileName);
      return symbols.get(symbol);
    }
    if (ts.isPropertyAccessExpression(node) && node.getText(source) === 'import.meta.dirname') {
      return path.dirname(source.fileName);
    }
    if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.PlusToken) {
      const left = value(node.left), right = value(node.right);
      return left === undefined || right === undefined ? undefined : left + right;
    }
    const operation = node.expression && nodeOperation(state, node.expression);
    const globalURL = ts.isNewExpression(node) && node.expression.getText(source) === 'URL'
      && !state.checker.getSymbolAtLocation(node.expression);
    if (ts.isNewExpression(node) && (globalURL
      || (operation?.module === 'url' && operation.member === 'URL'))) {
      const literal = value(node.arguments?.[0]);
      const base = node.arguments?.[1]?.getText(source);
      return literal === undefined || base !== 'import.meta.url' || literal.includes('://')
        ? undefined : path.resolve(path.dirname(source.fileName), literal);
    }
    if (ts.isCallExpression(node)
      && operation?.module === 'path' && /(?:^|\.)(?:join|resolve)$/.test(operation.member)) {
      const parts = node.arguments.map(value);
      if (!parts.length || parts.some(part => part === undefined)
        || operation.member.includes('win32')) return undefined;
      if (operation.member.endsWith('resolve')) {
        return parts.some(part => path.isAbsolute(part)) ? path.resolve(...parts) : undefined;
      }
      return path.join(...parts);
    }
    return undefined;
  };
  return value;
}

function nodeOperation(state, expression, seen = new Set()) {
  const { ts, checker } = state;
  const members = [];
  while (ts.isPropertyAccessExpression(expression) || ts.isElementAccessExpression(expression)) {
    members.unshift(expression.name?.text || '*');
    expression = expression.expression;
  }
  const symbol = checker.getSymbolAtLocation(expression);
  const declaration = symbol?.declarations?.[0];
  if (!declaration || seen.has(declaration)) return undefined;
  seen.add(declaration);
  let specifier, member;
  if (ts.isImportSpecifier(declaration)) {
    specifier = declaration.parent.parent.parent.moduleSpecifier;
    member = (declaration.propertyName || declaration.name).text;
  } else if (ts.isNamespaceImport(declaration)) {
    specifier = declaration.parent.parent.moduleSpecifier;
  } else if (ts.isImportClause(declaration)) {
    specifier = declaration.parent.moduleSpecifier;
  } else if (ts.isImportEqualsDeclaration(declaration)) {
    specifier = declaration.moduleReference.expression;
  } else {
    const variable = ts.isBindingElement(declaration) ? declaration.parent.parent : declaration;
    const initial = variable.initializer;
    if (!initial) return undefined;
    if (!ts.isCallExpression(initial) || initial.expression.getText() !== 'require') {
      const operation = nodeOperation(state, initial, seen);
      if (!operation) return undefined;
      if (ts.isBindingElement(declaration)) {
        members.unshift((declaration.propertyName || declaration.name).text);
      }
      return { module: operation.module,
        member: [operation.member, ...members].filter(Boolean).join('.') };
    }
    if (checker.getSymbolAtLocation(initial.expression)) return undefined;
    specifier = initial.arguments[0];
    if (ts.isBindingElement(declaration)) {
      member = (declaration.propertyName || declaration.name).text;
    }
  }
  if (!specifier || !ts.isStringLiteralLike(specifier)) return undefined;
  if (member) members.unshift(member);
  return { module: specifier.text.replace(/^node:/, ''), member: members.join('.') };
}

if (require.main === module) {
  const request = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
  process.stdout.write(JSON.stringify(extract(request)));
}
module.exports = { extract };
