//! oracle serialize <turtle|trig|ntriples|nquads> [base=IRI] [prefix=NAME=IRI]... < nquads
//!     Reads N-Quads and writes them with oxttl's serializer for the format,
//!     with the given base IRI and prefixes. Turtle and N-Triples drop the
//!     graph name. Used to check gordf's serializers byte for byte.

use oxrdf::Quad;
use oxttl::{NQuadsParser, NQuadsSerializer, NTriplesSerializer, TriGSerializer, TurtleSerializer};
use std::io::{self, Read, Write};
use std::process::exit;

fn fail(msg: impl std::fmt::Display) -> ! {
    eprintln!("{msg}");
    exit(1)
}

pub fn run(args: &[String]) {
    let Some(format) = args.first() else {
        fail("usage: oracle serialize <turtle|trig|ntriples|nquads> [base=IRI] [prefix=NAME=IRI]...")
    };
    let mut base = None;
    let mut prefixes = Vec::new();
    for arg in &args[1..] {
        if let Some(b) = arg.strip_prefix("base=") {
            base = Some(b.to_owned());
        } else if let Some((name, iri)) = arg.strip_prefix("prefix=").and_then(|p| p.split_once('=')) {
            prefixes.push((name.to_owned(), iri.to_owned()));
        } else {
            fail(format!("unknown argument {arg}"));
        }
    }
    let mut input = Vec::new();
    io::stdin().read_to_end(&mut input).unwrap_or_else(|e| fail(e));
    let quads: Vec<Quad> = NQuadsParser::new()
        .for_slice(&input)
        .collect::<Result<_, _>>()
        .unwrap_or_else(|e| fail(e));
    let out = match format.as_str() {
        "turtle" => {
            let mut s = TurtleSerializer::new();
            if let Some(b) = &base {
                s = s.with_base_iri(b).unwrap_or_else(|e| fail(e));
            }
            for (n, i) in &prefixes {
                s = s.with_prefix(n, i).unwrap_or_else(|e| fail(e));
            }
            let mut w = s.for_writer(Vec::new());
            for q in &quads {
                w.serialize_triple(q.as_ref()).unwrap_or_else(|e| fail(e));
            }
            w.finish().unwrap_or_else(|e| fail(e))
        }
        "trig" => {
            let mut s = TriGSerializer::new();
            if let Some(b) = &base {
                s = s.with_base_iri(b).unwrap_or_else(|e| fail(e));
            }
            for (n, i) in &prefixes {
                s = s.with_prefix(n, i).unwrap_or_else(|e| fail(e));
            }
            let mut w = s.for_writer(Vec::new());
            for q in &quads {
                w.serialize_quad(q).unwrap_or_else(|e| fail(e));
            }
            w.finish().unwrap_or_else(|e| fail(e))
        }
        "ntriples" => {
            let mut w = NTriplesSerializer::new().for_writer(Vec::new());
            for q in &quads {
                w.serialize_triple(q.as_ref()).unwrap_or_else(|e| fail(e));
            }
            w.finish()
        }
        "nquads" => {
            let mut w = NQuadsSerializer::new().for_writer(Vec::new());
            for q in &quads {
                w.serialize_quad(q).unwrap_or_else(|e| fail(e));
            }
            w.finish()
        }
        other => fail(format!("unknown format {other}")),
    };
    io::stdout().write_all(&out).unwrap_or_else(|e| fail(e));
}
