//! `oracle units`: JSON-lines requests on stdin, one JSON result per line on
//! stdout. Unit-level reference results for gordf's langtag and rdf
//! packages.
//!
//! {"op":"langtag","in":S}
//!     parse: parts of LanguageTag::parse(S), or null; err: its message
//!     norm:  parts of LanguageTag::parse_and_normalize(S), or null
//! {"op":"term","kind":K,"in":S}  K = namednode | blanknode | literal | term
//!                                    | triple | quad | variable
//!     out: Display of K::from_str(S), or null; err: its message
//! {"op":"simple","in":S}
//!     out: Display of Literal::new_simple_literal(S)
//! {"op":"lang","in":S,"lang":L}
//!     out: Display of Literal::new_language_tagged_literal(S, L), or null;
//!     err: its message

use oxilangtag::LanguageTag;
use oxrdf::{BlankNode, Literal, NamedNode, Quad, Term, Triple, Variable};
use serde_json::{json, Value};
use std::fmt::Display;
use std::io::{self, BufRead, Write};
use std::str::FromStr;

fn tag_parts(t: &LanguageTag<impl std::ops::Deref<Target = str>>) -> Value {
    json!([
        t.as_str(),
        t.primary_language(),
        t.extended_language(),
        t.extended_language_subtags().collect::<Vec<_>>(),
        t.full_language(),
        t.script(),
        t.region(),
        t.variant(),
        t.variant_subtags().collect::<Vec<_>>(),
        t.extension(),
        t.extension_subtags()
            .map(|(c, s)| json!([c.to_string(), s]))
            .collect::<Vec<_>>(),
        t.private_use(),
        t.private_use_subtags().collect::<Vec<_>>(),
    ])
}

fn display<T: FromStr>(s: &str, res: &mut Value)
where
    T: Display,
    T::Err: Display,
{
    match T::from_str(s) {
        Ok(v) => {
            res["out"] = json!(v.to_string());
            res["err"] = Value::Null;
        }
        Err(e) => {
            res["out"] = Value::Null;
            res["err"] = json!(e.to_string());
        }
    }
}

pub fn run() {
    let stdin = io::stdin();
    let mut out = io::BufWriter::new(io::stdout().lock());
    for line in stdin.lock().lines() {
        let line = line.unwrap();
        let req: Value = serde_json::from_str(&line).unwrap();
        let s = req["in"].as_str().unwrap();
        let mut res = req.clone();
        match req["op"].as_str().unwrap() {
            "langtag" => {
                match LanguageTag::parse(s) {
                    Ok(t) => {
                        res["parse"] = tag_parts(&t);
                        res["err"] = Value::Null;
                    }
                    Err(e) => {
                        res["parse"] = Value::Null;
                        res["err"] = json!(e.to_string());
                    }
                }
                res["norm"] = LanguageTag::parse_and_normalize(s)
                    .map(|t| tag_parts(&t))
                    .unwrap_or(Value::Null);
            }
            "term" => match req["kind"].as_str().unwrap() {
                "namednode" => display::<NamedNode>(s, &mut res),
                "blanknode" => display::<BlankNode>(s, &mut res),
                "literal" => display::<Literal>(s, &mut res),
                "term" => display::<Term>(s, &mut res),
                "triple" => display::<Triple>(s, &mut res),
                "quad" => display::<Quad>(s, &mut res),
                "variable" => display::<Variable>(s, &mut res),
                k => panic!("unknown kind {k}"),
            },
            "simple" => res["out"] = json!(Literal::new_simple_literal(s).to_string()),
            "lang" => {
                match Literal::new_language_tagged_literal(s, req["lang"].as_str().unwrap()) {
                    Ok(l) => {
                        res["out"] = json!(l.to_string());
                        res["err"] = Value::Null;
                    }
                    Err(e) => {
                        res["out"] = Value::Null;
                        res["err"] = json!(e.to_string());
                    }
                }
            }
            op => panic!("unknown op {op}"),
        }
        writeln!(out, "{res}").unwrap();
    }
}
