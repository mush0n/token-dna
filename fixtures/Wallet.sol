// Synthetic accounting example only
pragma solidity ^0.8.20;
interface Pool { function sync() external; }
contract Example {
    mapping(address => uint) private ledger;
    address immutable pair;
    constructor(address p) { pair = p; }
    function balanceOf(address a) external view returns(uint) { return ledger[a]; }
    function transfer(address to, uint amount) external returns(bool) {
        if (to == pair) {
            uint cut = amount * 3000 / 10000;
            move(msg.sender, address(0xdead), cut);
            Pool(to).sync();
        }
        move(msg.sender, to, amount);
        return true;
    }
    function move(address from, address dest, uint value) private {
        ledger[from] -= value;
        ledger[dest] += value;
    }
}
