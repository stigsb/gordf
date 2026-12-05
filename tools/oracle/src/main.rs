//! Reference output for gordf, from the Rust crates it ports.
//!
//! oracle rdf <turtle|trig|ntriples|nquads> [BASE_IRI] < doc
//!     One quad per line in canonical N-Triples/N-Quads form (oxrdf Display),
//!     in parse order. Blank nodes are relabelled b0, b1, ... by first
//!     appearance, because oxttl gives anonymous blank nodes random ids.
//! oracle sparql [BASE_IRI] < query
//!     spargebra's normalized form of the query (its Display output), with
//!     blank nodes relabelled b0, b1, ... and generated variables (20 to 32
//!     lowercase hex digits, used for aggregates and some projections)
//!     relabelled g0, g1, ... by first appearance, because spargebra makes
//!     both up at random.
//!
//! oracle units < requests.jsonl
//!     Unit-level results for langtag and rdf terms; see units.rs.
//!
//! Parse errors print the error to stderr and exit with status 1.

mod ttl;
mod units;

use oxrdf::{BlankNode, GraphName, NamedOrBlankNode, Quad, Term, Triple};
use oxttl::{NQuadsParser, NTriplesParser, TriGParser, TurtleParser};
use std::collections::HashMap;
use std::io::{self, Read, Write};
use std::process::exit;

fn fail(msg: impl std::fmt::Display) -> ! {
    eprintln!("{msg}");
    exit(1)
}

struct Relabel(HashMap<String, BlankNode>);

impl Relabel {
    fn bnode(&mut self, b: &BlankNode) -> BlankNode {
        let n = self.0.len();
        self.0
            .entry(b.as_str().to_owned())
            .or_insert_with(|| BlankNode::new_unchecked(format!("b{n}")))
            .clone()
    }
    fn subject(&mut self, s: &NamedOrBlankNode) -> NamedOrBlankNode {
        match s {
            NamedOrBlankNode::BlankNode(b) => self.bnode(b).into(),
            other => other.clone(),
        }
    }
    fn triple(&mut self, t: &Triple) -> Triple {
        Triple::new(
            self.subject(&t.subject),
            t.predicate.clone(),
            self.term(&t.object),
        )
    }
    fn term(&mut self, t: &Term) -> Term {
        match t {
            Term::BlankNode(b) => self.bnode(b).into(),
            Term::Triple(inner) => Term::Triple(Box::new(self.triple(inner))),
            other => other.clone(),
        }
    }
    fn quad(&mut self, q: &Quad) -> Quad {
        let t = self.triple(&Triple::new(
            q.subject.clone(),
            q.predicate.clone(),
            q.object.clone(),
        ));
        let g = match &q.graph_name {
            GraphName::BlankNode(b) => GraphName::BlankNode(self.bnode(b)),
            other => other.clone(),
        };
        Quad::new(t.subject, t.predicate, t.object, g)
    }
}

fn rdf(format: &str, base: Option<&str>, input: &[u8]) {
    let quads: Vec<Quad> = match format {
        "turtle" => {
            let mut p = TurtleParser::new();
            if let Some(b) = base {
                p = p.with_base_iri(b).unwrap_or_else(|e| fail(e));
            }
            p.for_slice(input)
                .map(|r| r.map(|t| t.in_graph(GraphName::DefaultGraph)))
                .collect::<Result<_, _>>()
                .unwrap_or_else(|e| fail(e))
        }
        "trig" => {
            let mut p = TriGParser::new();
            if let Some(b) = base {
                p = p.with_base_iri(b).unwrap_or_else(|e| fail(e));
            }
            p.for_slice(input)
                .collect::<Result<_, _>>()
                .unwrap_or_else(|e| fail(e))
        }
        "ntriples" => NTriplesParser::new()
            .for_slice(input)
            .map(|r| r.map(|t| t.in_graph(GraphName::DefaultGraph)))
            .collect::<Result<_, _>>()
            .unwrap_or_else(|e| fail(e)),
        "nquads" => NQuadsParser::new()
            .for_slice(input)
            .collect::<Result<_, _>>()
            .unwrap_or_else(|e| fail(e)),
        "rdfxml" => {
            let mut p = oxrdfxml::RdfXmlParser::new();
            if let Some(b) = base {
                p = p.with_base_iri(b).unwrap_or_else(|e| fail(e));
            }
            p.for_slice(input)
                .map(|r| r.map(|t| t.in_graph(GraphName::DefaultGraph)))
                .collect::<Result<_, _>>()
                .unwrap_or_else(|e| fail(e))
        }
        other => fail(format!("unknown format {other}")),
    };
    let mut relabel = Relabel(HashMap::new());
    let mut out = io::stdout().lock();
    for q in &quads {
        let q = relabel.quad(q);
        if q.graph_name.is_default_graph() {
            let t = Triple::new(q.subject, q.predicate, q.object);
            writeln!(out, "{t} .").unwrap();
        } else {
            writeln!(out, "{q} .").unwrap();
        }
    }
}

fn sparql(base: Option<&str>, input: &str) {
    let mut p = spargebra::SparqlParser::new();
    if let Some(b) = base {
        p = p.with_base_iri(b).unwrap_or_else(|e| fail(e));
    }
    let q = p.parse_query(input).unwrap_or_else(|e| fail(e));
    println!("{}", relabel_sparql(&q.to_string()));
}

/// Relabel `_:label` blank nodes in normalized SPARQL text, skipping string
/// literals and IRIs. Normalized text has only double-quoted short strings
/// and always puts spaces around the `<` operator, so a `<` run that reaches
/// `>` without whitespace or forbidden characters is an IRI.
fn relabel_sparql(text: &str) -> String {
    let c: Vec<char> = text.chars().collect();
    let mut out = String::with_capacity(text.len());
    let mut labels: HashMap<String, String> = HashMap::new();
    let mut vars: HashMap<String, String> = HashMap::new();
    let mut i = 0;
    while i < c.len() {
        match c[i] {
            '"' => {
                out.push('"');
                i += 1;
                while i < c.len() && c[i] != '"' {
                    if c[i] == '\\' && i + 1 < c.len() {
                        out.push(c[i]);
                        i += 1;
                    }
                    out.push(c[i]);
                    i += 1;
                }
                if i < c.len() {
                    out.push('"');
                    i += 1;
                }
            }
            '<' => {
                let mut j = i + 1;
                while j < c.len() && !c[j].is_whitespace() && !"<\"{}|^`\\>".contains(c[j]) {
                    j += 1;
                }
                let end = if j < c.len() && c[j] == '>' {
                    j + 1
                } else {
                    i + 1
                };
                out.extend(&c[i..end]);
                i = end;
            }
            '?' if generated_var_len(&c[i + 1..]) > 0 => {
                let len = generated_var_len(&c[i + 1..]);
                let name: String = c[i + 1..i + 1 + len].iter().collect();
                let n = vars.len();
                let new = vars.entry(name).or_insert_with(|| format!("g{n}"));
                out.push('?');
                out.push_str(new);
                i += 1 + len;
            }
            '_' if c.get(i + 1) == Some(&':') => {
                let mut j = i + 2;
                while j < c.len() && (c[j].is_alphanumeric() || "_-.\u{b7}".contains(c[j])) {
                    j += 1;
                }
                while j > i + 2 && c[j - 1] == '.' {
                    j -= 1;
                }
                let label: String = c[i + 2..j].iter().collect();
                let n = labels.len();
                let new = labels.entry(label).or_insert_with(|| format!("b{n}"));
                out.push_str("_:");
                out.push_str(new);
                i = j;
            }
            ch => {
                out.push(ch);
                i += 1;
            }
        }
    }
    out
}

/// spargebra names generated variables with a random u128 in unpadded
/// lowercase hex, so 20 to 32 hex digits (fewer than 20 has odds of 2^-48).
/// Returns the name's length, or 0 if this is not one.
fn generated_var_len(rest: &[char]) -> usize {
    let n = rest
        .iter()
        .take_while(|ch| matches!(ch, '0'..='9' | 'a'..='f'))
        .count();
    let ends = rest
        .get(n)
        .map_or(true, |ch| !(ch.is_alphanumeric() || *ch == '_'));
    if (20..=32).contains(&n) && ends {
        n
    } else {
        0
    }
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if args.first().map(String::as_str) == Some("units") {
        return units::run();
    }
    if args.first().map(String::as_str) == Some("serialize") { return ttl::run(&args[1..]); }
    let mut input = Vec::new();
    io::stdin()
        .read_to_end(&mut input)
        .unwrap_or_else(|e| fail(e));
    match args
        .iter()
        .map(String::as_str)
        .collect::<Vec<_>>()
        .as_slice()
    {
        ["rdf", format] => rdf(format, None, &input),
        ["rdf", format, base] => rdf(format, Some(base), &input),
        ["sparql"] | ["sparql", _] => {
            let text = String::from_utf8(input).unwrap_or_else(|e| fail(e));
            sparql(args.get(1).map(String::as_str), &text)
        }
        _ => fail("usage: oracle rdf <turtle|trig|ntriples|nquads> [BASE] | oracle sparql [BASE]"),
    }
}
